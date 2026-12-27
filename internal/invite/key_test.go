package invite

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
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
	server := inv.Server("")
	if server != "ZJ0oBK1g4EBxQn-KKriKfqNNqchnLSy8" {
		t.Errorf("the server's id is %s", server)
	}

	secret := bytes.Repeat([]byte{4}, 32)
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
	for _, want := range []struct{ data, code, box string }{
		{start + `}`, "GBCNSBDSD5P7TCS2BHBI2M3D4Q", "h_Id9Ie6Asf_ksvjTb4Wv3Hd5F6Hcsvq"},
		{start + `,"k":{"n":1,"t":1800000000000,"k":"BAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQ=",` +
			`"s":"J/SZMTMbD5meMggj3eqZ9l5Q2sCUf6Tga5T5E1b5rw7d76IIurBPjf3i41bVeDaK/MqrqkCIqqaht/KtMROMDA=="}}`,
			"EHLS5Z3L7KI4MRLTU6WS57XZ6U", "DcuJoWKzJQNWaPdAKl37Ss0qO0ksKG2K"},
	} {
		if data, err := json.Marshal(inv); err != nil || string(data) != want.data {
			t.Errorf("the invite is %s, want %s", data, want.data)
		}
		if code := codeOf([]byte(want.data)); code != want.code || Box(code).Room() != want.box {
			t.Errorf("its code is %s, and leads to the box %s", code, Box(code).Room())
		}
		if back, err := Unpack(inv.Pack()); err != nil || back.Server("") != server || !bytes.Equal(back.Secret, inv.Secret) || (back.Key == nil) != (inv.Key == nil) {
			t.Errorf("read back: %+v, %v", back, err)
		}
		inv.Key = &key
	}
	key.At--
	if _, err := Unpack(inv.Pack()); err == nil {
		t.Error("an invite with a key that the owner didn't sign")
	}
	// Another device of theirs says that it was the one.
	key, err := NewKey(member, server, owner.Key(), 2, 5)
	if err != nil || !key.Valid(server, owner.Key()) || key.Maker(owner.Key()) != member.Key() {
		t.Errorf("a key by another device: %+v, %v", key, err)
	}
	if key.By = ""; key.Valid(server, owner.Key()) {
		t.Error("a key by the wrong device")
	}
	if key, err := NewKey(owner, server, owner.Key(), 6, 5); err != nil || key.Valid(server, owner.Key()) {
		t.Errorf("a key whose number is higher than its date: %v", err)
	}
}
