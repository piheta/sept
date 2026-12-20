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
		// Tokens can be anything, also with what separates the other parts.
		"a~b@node":                       "a~b@node:7378",
		"a@b@node":                       "a@b@node:7378",
		"~@node":                         "~@node:7378",
		"t0ken~" + pin + "@203.0.113.7":  "t0ken~" + pin + "@203.0.113.7:7378",
		"~" + pin + "@[2001:db8::1]:443": "~" + pin + "@[2001:db8::1]:443",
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

const pin = "47DEQpj8HBSa-_TImW-5JCeuQeRkm5NMpJWZG3hSuFU" // of nothing

func TestSplitPin(t *testing.T) {
	for in, want := range map[string][2]string{
		"":                        {"", ""},
		"t0ken":                   {"t0ken", ""},
		"t0ken~" + pin:            {"t0ken", pin},
		"~" + pin:                 {"", pin},
		"a~b~" + pin:              {"a~b", pin},
		pin:                       {pin, ""},
		"a~b":                     {"a~b", ""},
		"t0ken~":                  {"t0ken~", ""},
		"t0ken~" + pin[1:]:        {"t0ken~" + pin[1:], ""},
		"t0ken~" + pin + "A":      {"t0ken~" + pin + "A", ""},
		"t0ken~" + pin[:42] + "V": {"t0ken~" + pin[:42] + "V", ""}, // another spelling of the same bytes
		"t0ken~" + pin[:42] + "+": {"t0ken~" + pin[:42] + "+", ""},
		"t0ken~" + pin + "\n":     {"t0ken~" + pin + "\n", ""},
	} {
		if token, found := SplitPin(in); token != want[0] || found != want[1] {
			t.Errorf("%q split into %q and %q, want %q", in, token, found, want)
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

func TestPair(t *testing.T) {
	agreed := NewSecret()
	ab, ba := Pair(agreed, "alice", "bob"), Pair(agreed, "bob", "alice")
	if !bytes.Equal(ab, ba) || len(ab) != secretSize {
		t.Fatal("the order of the two changes the secret")
	}
	if bytes.Equal(ab, Pair(agreed, "alice", "carol")) || bytes.Equal(ab, Pair(NewSecret(), "alice", "bob")) {
		t.Error("different people or agreements give the same secret")
	}
	keys, err := Derive(ab, "")
	if err != nil {
		t.Fatal(err)
	}
	other, _ := Derive(Pair(agreed, "alice", "carol"), "")
	if keys.Knock() == other.Knock() || keys.Knock() == keys.Room() {
		t.Error("knocks don't tell chats apart")
	}
}
