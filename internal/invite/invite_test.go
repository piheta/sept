package invite

import (
	"bytes"
	"encoding/json"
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
	for _, bad := range []string{"", "s3cret@", "https://node.example.com", "node:0", "node:70000", "a b", "node/path",
		"node\tb", "node\n\nb", "node\u00a0b", "node(b)", "[fe80::1%a\nb]:7378", strings.Repeat("a", 254)} {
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
	code, box := in.Pack()
	out, err := Unpack(code, box)
	if err != nil || out.Name != in.Name || out.Node != in.Node || out.Owner != in.Owner || !bytes.Equal(out.Secret, in.Secret) {
		t.Fatalf("got %+v (%v), want %+v", out, err, in)
	}
	// Someone who has the code can seal for its box, but nothing that opens with it.
	other, another := in.Pack()
	his, _ := json.Marshal(Invite{Name: "The Den", Node: "elsewhere.example.com:443", Owner: owner.Key(), Secret: in.Secret})
	if len(code) != 26 || other == code || Box(other).Room() == Box(code).Room() {
		t.Errorf("two links have the codes %s and %s", code, other)
	}
	for name, sealed := range map[string][]byte{"nothing": nil, "what another link leads to": another, "something else": Box(code).Seal(his)} {
		if _, err := Unpack(code, sealed); err != ErrEnded {
			t.Errorf("%s in the box: %v", name, err)
		}
	}
	for name, change := range map[string]func(*Invite){
		"a short secret": func(i *Invite) { i.Secret = i.Secret[1:] },
		"no owner":       func(i *Invite) { i.Owner = "" },
		"a line break":   func(i *Invite) { i.Owner = i.Owner[:9] + "\n" + i.Owner[9:] },
		"no node":        func(i *Invite) { i.Node = "" },
	} {
		bad := in
		change(&bad)
		if _, err := Unpack(bad.Pack()); err != ErrInvalid {
			t.Errorf("an invite with %s: %v", name, err)
		}
	}
	// Someone with a later version may give us one that has something else in it.
	newer := []byte(`{"v":99,"s":{"no":"secret"}}`)
	if _, err := Unpack(codeOf(newer), Box(codeOf(newer)).Seal(newer)); err != ErrNewer {
		t.Errorf("an invite that needs a newer version: %v", err)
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

// Everyone has to take the same of two keys, also if they are from the same moment.
func TestWhichKeyCounts(t *testing.T) {
	inOrder := []Key{{N: 1, At: 7, Sig: []byte("b")}, {N: 1, At: 5, Sig: []byte("a")}, {N: 1, At: 5, Sig: []byte("b")}, {N: 2, At: 9}}
	for i, k := range inOrder {
		for j, other := range inOrder {
			if k.Replaces(other) != (i > j) {
				t.Errorf("%+v replaces %+v: %v", k, other, i <= j)
			}
		}
	}
}
