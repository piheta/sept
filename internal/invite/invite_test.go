package invite

import (
	"bytes"
	"strings"
	"testing"

	"github.com/piheta/sept/internal/identity"
)

func TestNormalizeNode(t *testing.T) {
	for in, want := range map[string]string{
		"node.example.com":        "node.example.com:7378",
		" Node.Example.com:443 ":  "node.example.com:443",
		"s3cret@node.example.com": "s3cret@node.example.com:7378",
		"Bücher.example":          "xn--bcher-kva.example:7378",
		"my_node:1234":            "my_node:1234",
		"192.168.1.5":             "192.168.1.5:7378",
		"[::1]:9000":              "[::1]:9000",
		"::1":                     "[::1]:7378",
	} {
		got, err := NormalizeNode(in)
		if err != nil || got != want {
			t.Errorf("%q became %q (%v), want %q", in, got, err, want)
			continue
		}
		if again, err := NormalizeNode(got); err != nil || again != got {
			t.Errorf("%q isn't stable: %q (%v)", got, again, err)
		}
	}
	for _, bad := range []string{"", "s3cret@", "https://node.example.com", "node:0", "node:70000", "a b", "node/path"} {
		if got, err := NormalizeNode(bad); err == nil {
			t.Errorf("accepted %q as %q", bad, got)
		}
	}
}

func TestInvite(t *testing.T) {
	owner, err := identity.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	in := Invite{Name: "The Den", Node: "node.example.com:443", Owner: owner.Key(), Secret: NewSecret()}
	out, err := Parse("  " + in.String() + "\n")
	if err != nil || out.Name != in.Name || out.Node != in.Node || out.Owner != in.Owner || !bytes.Equal(out.Secret, in.Secret) {
		t.Fatalf("got %+v (%v), want %+v", out, err, in)
	}
	for name, change := range map[string]func(*Invite){
		"a short secret": func(i *Invite) { i.Secret = i.Secret[1:] },
		"no owner":       func(i *Invite) { i.Owner = "" },
		"a line break":   func(i *Invite) { i.Owner = i.Owner[:9] + "\n" + i.Owner[9:] },
		"no node":        func(i *Invite) { i.Node = "" },
	} {
		bad := in
		change(&bad)
		if _, err := Parse(bad.String()); err == nil {
			t.Errorf("accepted an invite with %s", name)
		}
	}
	if _, err := Parse(strings.TrimPrefix(in.String(), "sept://")); err == nil {
		t.Error("accepted something that isn't an invite link")
	}
}

func TestKeys(t *testing.T) {
	secret := NewSecret()
	derive := func(secret []byte, owner string) *Keys {
		t.Helper()
		k, err := Derive(secret, owner)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	a, same := derive(secret, "alice"), derive(secret, "alice")
	sealed := a.Seal([]byte("hello"))
	if plain, err := same.Open(sealed); err != nil || string(plain) != "hello" || a.Room() != same.Room() {
		t.Errorf("the same secret and owner should give the same keys (%v)", err)
	}
	for name, other := range map[string]*Keys{"owner": derive(secret, "mallory"), "secret": derive(NewSecret(), "alice")} {
		if _, err := other.Open(sealed); err == nil || other.Room() == a.Room() {
			t.Errorf("another %s should give other keys", name)
		}
	}
	if bytes.Equal(a.Media("one"), a.Media("two")) || a.Call("one") == a.Call("two") {
		t.Error("voice channels should have their own keys and ids")
	}
	sealed[len(sealed)-1] ^= 1
	if _, err := a.Open(sealed); err == nil {
		t.Error("opened a payload that was tampered with")
	}
}
