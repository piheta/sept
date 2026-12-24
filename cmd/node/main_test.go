package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/piheta/sept/internal/client"
	"github.com/piheta/sept/internal/identity"
	"github.com/piheta/sept/internal/invite"
	"github.com/piheta/sept/internal/proto"
)

// output is what a node prints while it runs.
type output struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (o *output) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.text.Write(p)
}

func (o *output) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.text.String()
}

// address is the one line that has one. It comes right after the node is up.
func (o *output) address() string {
	for range 100 {
		for line := range strings.Lines(o.String()) {
			if strings.Contains(line, "@") {
				return strings.TrimSpace(line)
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	return ""
}

// waitFor returns what was printed once it contains text.
func (o *output) waitFor(text string) string {
	for range 100 {
		if printed := o.String(); strings.Contains(printed, text) {
			return printed
		}
		time.Sleep(20 * time.Millisecond)
	}
	return o.String()
}

// shown is what -address prints.
func shown(t *testing.T, dir string) string {
	t.Helper()
	var out output
	if err := run(t.Context(), []string{"-address", "-data", dir}, &out); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	if !strings.HasSuffix(text, "\n") || strings.Count(text, "\n") != 1 {
		t.Errorf("-address printed %q", text)
	}
	return strings.TrimSpace(text)
}

// start runs a node on this machine until the test ends or stop is called.
func start(t *testing.T, port int, args ...string) (out *output, stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	out = &output{}
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, append([]string{"-port", fmt.Sprint(port)}, args...), out)
	}()
	stop = sync.OnceFunc(func() {
		cancel()
		if err := <-done; err != nil && !strings.Contains(err.Error(), "closed") {
			t.Error(err)
		}
	})
	t.Cleanup(stop)
	for range 100 {
		if c, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port)); err == nil {
			c.Close()
			return out, stop
		}
		select {
		case err := <-done:
			done <- nil
			t.Fatal(err)
		case <-time.After(50 * time.Millisecond):
		}
	}
	t.Fatal("the node doesn't answer")
	return nil, nil
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func newIdentity(t *testing.T) *identity.Identity {
	t.Helper()
	id, err := identity.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// online keeps a connection as an app does.
func online(t *testing.T, address string) *client.Conn {
	t.Helper()
	up := make(chan struct{}, 10)
	c := &client.Conn{
		Address: address, ID: newIdentity(t), OnOnline: func(proto.Ready) { up <- struct{}{} },
		OnFrame: func(proto.Frame) {}, OnOffline: func() {}, OnRefused: func(*client.Refused) {},
	}
	ctx, cancel := context.WithCancel(t.Context())
	var running sync.WaitGroup
	running.Go(func() { c.Run(ctx) })
	t.Cleanup(func() { cancel(); running.Wait() })
	select {
	case <-up:
	case <-time.After(10 * time.Second):
		t.Fatal("not online")
	}
	return c
}

func TestOwnCertificate(t *testing.T) {
	dir, port := t.TempDir(), freePort(t)
	out, stop := start(t, port, "-data", dir, "-own-cert", "-host", "127.0.0.1")
	address := out.address()
	if !strings.HasSuffix(address, fmt.Sprintf("@127.0.0.1:%d", port)) {
		t.Fatalf("the address is %q", address)
	}
	token, _ := invite.SplitToken(address)
	if token, pin := invite.SplitPin(token); len(token) < 20 || pin == "" {
		t.Errorf("%q has no token or no pin", address)
	}
	c := online(t, address)
	room, piece := rand.Text(), []byte(rand.Text())
	if err := c.Send(proto.TJoin, proto.Join{Room: room, Profile: []byte("p")}); err != nil {
		t.Fatal(err)
	}
	var err error
	for range 50 { // until the node has handled that
		if err = c.Put(t.Context(), room, piece); err == nil {
			break
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	if got, err := c.Get(t.Context(), room, proto.PieceID(piece)); err != nil || !bytes.Equal(got, piece) {
		t.Errorf("got %q back (%v)", got, err)
	}
	for _, name := range []string{keyFile, tokenFile, addressFile} {
		if info, err := os.Stat(filepath.Join(dir, name)); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v (%v)", name, info, err)
		}
	}
	if got := shown(t, dir); got != address {
		t.Errorf("-address prints %q, want %q", got, address)
	}

	stop()
	// What it prints may end up in a log, so the token only shows the first time.
	out, stop = start(t, port, "-data", dir, "-own-cert", "-host", "127.0.0.1")
	hint := "sept-node -address -data " + dir
	if text, secret := out.waitFor(hint), strings.Split(token, "~")[0]; strings.Contains(text, secret) || !strings.Contains(text, hint) {
		t.Errorf("after a restart it printed %q", text)
	}
	if err := client.Check(t.Context(), address, newIdentity(t)); err != nil {
		t.Error(err)
	}
	if again := shown(t, dir); again != address {
		t.Errorf("after a restart the address is %q, was %q", again, address)
	}
	stop()

	// With another token and place it's still the same key.
	out, _ = start(t, port, "-data", dir, "-own-cert", "-host", "localhost:443, 127.0.0.1", "-token", "mine")
	out.waitFor(hint)
	_, pin := invite.SplitPin(token)
	if got, want := shown(t, dir), "mine~"+pin+"@localhost:443"; got != want {
		t.Errorf("the address is %q, want %q", got, want)
	}
	if err := client.Check(t.Context(), fmt.Sprintf("mine~%s@127.0.0.1:%d", pin, port), newIdentity(t)); err != nil {
		t.Error(err)
	}
}

// A node that had a token can let everyone in, and keeps its key.
func TestOpenNode(t *testing.T) {
	dir, port := t.TempDir(), freePort(t)
	out, stop := start(t, port, "-data", dir, "-own-cert", "-host", "127.0.0.1")
	token, host := invite.SplitToken(out.address())
	_, pin := invite.SplitPin(token)
	stop()
	out, _ = start(t, port, "-data", dir, "-own-cert", "-host", "127.0.0.1", "-open")
	out.waitFor("sept-node -address")
	address := "~" + pin + "@" + host
	if got := shown(t, dir); got != address {
		t.Errorf("the address is %q, want %q", got, address)
	}
	if err := client.Check(t.Context(), address, newIdentity(t)); err != nil {
		t.Error(err)
	}
	other := "~" + strings.Repeat("A", len(pin)) + "@" + host
	if err := client.Check(t.Context(), other, newIdentity(t)); err == nil {
		t.Error("took a node with another key for ours")
	}
}

// Without -own-cert, nothing is new.
// Someone can send many files at once. The pieces that wait for their turn must not
// hold up the others, also with TLS, where HTTP/2 would send them together.
func TestManyPieces(t *testing.T) {
	port := freePort(t)
	out, _ := start(t, port, "-data", t.TempDir(), "-own-cert", "-host", "127.0.0.1")
	c := online(t, out.address())
	if err := c.Send(proto.TJoin, proto.Join{Room: "room"}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	var sending sync.WaitGroup
	for i := range 32 {
		sending.Go(func() {
			piece := bytes.Repeat([]byte{byte(i)}, 1<<20)
			if err := c.Put(ctx, "room", piece); err != nil {
				t.Errorf("piece %d: %v", i, err)
			}
		})
	}
	sending.Wait()
}

func TestOtherNodes(t *testing.T) {
	id := newIdentity(t)
	dir, port := t.TempDir(), freePort(t)
	out, stop := start(t, port, "-data", dir)
	if err := client.Check(t.Context(), fmt.Sprintf("localhost:%d", port), id); err != nil {
		t.Errorf("plain: %v", err)
	}
	if entries, _ := filepath.Glob(filepath.Join(dir, "t*")); out.String() != "" || len(entries) > 0 {
		t.Errorf("printed %q and made %q", out.String(), entries)
	}
	if err := run(t.Context(), []string{"-address", "-data", dir}, out); err == nil {
		t.Error("showed an address that doesn't exist")
	}
	stop()

	// A pin works for any certificate, also one that has a name in it.
	srv := httptest.NewUnstartedServer(nil)
	srv.StartTLS()
	defer srv.Close()
	pair, files := srv.TLS.Certificates[0], t.TempDir()
	key, err := x509.MarshalPKCS8PrivateKey(pair.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	certPath, keyPath := filepath.Join(files, "cert.pem"), filepath.Join(files, "key.pem")
	for path, block := range map[string]*pem.Block{certPath: {Type: "CERTIFICATE", Bytes: pair.Certificate[0]}, keyPath: {Type: "PRIVATE KEY", Bytes: key}} {
		if err := os.WriteFile(path, pem.EncodeToMemory(block), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("SEPT_NODE_TOKEN", "mine")
	start(t, port, "-data", t.TempDir(), "-tls-cert", certPath, "-tls-key", keyPath)
	pin := invite.Pin(srv.Certificate())
	if err := client.Check(t.Context(), fmt.Sprintf("mine~%s@127.0.0.1:%d", pin, port), id); err != nil {
		t.Errorf("-tls-cert: %v", err)
	}
	if err := client.Check(t.Context(), fmt.Sprintf("~%s@127.0.0.1:%d", pin, port), id); err == nil {
		t.Error("SEPT_NODE_TOKEN had no effect")
	}
}

func TestOptions(t *testing.T) {
	for _, c := range []struct {
		env     map[string]string
		args    []string
		problem string
	}{
		{nil, []string{"-own-cert"}, "needs -host"},
		{map[string]string{"SEPT_NODE_OWN_CERT": "true"}, nil, "needs -host"},
		{map[string]string{"SEPT_NODE_OWN_CERT": "true"}, []string{"-tls-cert", "a", "-tls-key", "b"}, "exclude each other"},
		{map[string]string{"SEPT_NODE_OWN_CERT": "true", "SEPT_NODE_TLS_CERT": "a"}, []string{"-own-cert=false"}, "go together"},
		{map[string]string{"SEPT_NODE_PORT": "tcp://192.0.2.1:7378"}, nil, "SEPT_NODE_PORT"},
		{map[string]string{"SEPT_NODE_PORT": ""}, []string{"-own-cert"}, "needs -host"},
		{nil, []string{"-own-cert", "-host", "a/b"}, "-host a/b"},
		{nil, []string{"-own-cert", "-host", "127.0.0.1", "-open", "-token", "a"}, "exclude each other"},
		{nil, []string{"start"}, "start"},
	} {
		for name, value := range c.env {
			t.Setenv(name, value)
		}
		err := run(t.Context(), append([]string{"-data", t.TempDir()}, c.args...), &output{})
		if err == nil || !strings.Contains(err.Error(), c.problem) {
			t.Errorf("%v %v: %v, want %q", c.env, c.args, err, c.problem)
		}
		for name := range c.env {
			os.Unsetenv(name)
		}
	}
	var out output
	if err := run(t.Context(), []string{"-version"}, &out); err != nil || out.String() != version+"\n" {
		t.Errorf("-version prints %q (%v)", out.String(), err)
	}
}

func TestDamagedKey(t *testing.T) {
	dir := t.TempDir()
	for _, content := range []string{"", "nonsense"} {
		if err := os.WriteFile(filepath.Join(dir, keyFile), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		// A new key would mean a new address, which is for people to decide.
		if _, err := ownCertificate(dir); err == nil || !strings.Contains(err.Error(), keyFile) {
			t.Errorf("with %q as the key: %v", content, err)
		}
	}
}
