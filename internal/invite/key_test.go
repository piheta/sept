package invite

import (
	"bytes"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/piheta/sept/internal/identity"
)

// Apps of different versions have to agree on every byte of this. The values were
// checked with a second implementation.
func TestKeyVector(t *testing.T) {
	person := func(seed byte) *identity.Identity {
		t.Helper()
		dir := t.TempDir()
		err := os.WriteFile(filepath.Join(dir, "identity.key"), bytes.Repeat([]byte{seed}, 32), 0o600)
		id, err2 := identity.Load(dir)
		if err := errors.Join(err, err2); err != nil {
			t.Fatal(err)
		}
		return id
	}
	owner, member := person(1), person(2)
	inv := Invite{Name: "Den", Node: "203.0.113.7:7378", Owner: owner.Key(), Secret: bytes.Repeat([]byte{3}, 32)}
	server := inv.Server()
	if server != "ZJ0oBK1g4EBxQn-KKriKfqNNqchnLSy8" {
		t.Errorf("the server's id is %s", server)
	}

	// The copy of the new secret that the owner sealed for the member.
	agreed, err := member.Agree(owner.Key())
	if err != nil {
		t.Fatal(err)
	}
	chat, err := Derive(Pair(agreed, owner.Key(), member.Key()), "")
	if err != nil {
		t.Fatal(err)
	}
	keys, err := chat.Handing(server)
	if err != nil {
		t.Fatal(err)
	}
	box, _ := base64.StdEncoding.DecodeString("BQUFBQUFBQUFBQUFBQUFBQUFBQUFBQUFUUUFITX/fCa7cF9K3yHE9FKUem+Fk1lcqs4L+oOkjZOXSej7/WPfnG3UKdj/Dv9p")
	secret, err := keys.Open(box)
	if err != nil || !bytes.Equal(secret, bytes.Repeat([]byte{4}, 32)) {
		t.Fatalf("the copy has %x, %v", secret, err)
	}

	sig, _ := base64.RawURLEncoding.DecodeString("J_SZMTMbD5meMggj3eqZ9l5Q2sCUf6Tga5T5E1b5rw7d76IIurBPjf3i41bVeDaK_MqrqkCIqqaht_KtMROMDA")
	key := Key{N: 1, At: 1800000000000, Secret: secret, Sig: sig}
	if !key.Valid(server, owner.Key()) || key.Valid(server, member.Key()) || key.Valid("elsewhere", owner.Key()) {
		t.Error("the owner's signature doesn't fit, or fits something else")
	}
	if now, err := Derive(secret, owner.Key()); err != nil || now.Room() != "bfZRe3rJlF0hR-0vm-o8y3SMblS1UQN7" {
		t.Errorf("the new room is %s, %v", now.Room(), err)
	}

	const start = `{"n":"Den","a":"203.0.113.7:7378","o":"iojj3XQJ8ZX9UtstPLpdcspnCb8dlBIb83SIAbQPb1w",` +
		`"s":"AwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwM="`
	for _, want := range []string{
		start + `}`,
		start + `,"k":{"n":1,"t":1800000000000,"k":"BAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQ=",` +
			`"s":"J/SZMTMbD5meMggj3eqZ9l5Q2sCUf6Tga5T5E1b5rw7d76IIurBPjf3i41bVeDaK/MqrqkCIqqaht/KtMROMDA=="}}`,
	} {
		text := inv.String()
		if data, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(text, prefix)); err != nil || string(data) != want {
			t.Errorf("the invite is %s, want %s", data, want)
		}
		if back, err := Parse(text); err != nil || back.Server() != server || !bytes.Equal(back.Secret, inv.Secret) || (back.Key == nil) != (inv.Key == nil) {
			t.Errorf("read back: %+v, %v", back, err)
		}
		inv.Key = &key
	}
	key.At--
	if _, err := Parse(inv.String()); err == nil {
		t.Error("an invite with a key that the owner didn't sign")
	}
}
