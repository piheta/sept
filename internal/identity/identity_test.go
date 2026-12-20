package identity

import (
	"bytes"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/sha512"
	"encoding/base64"
	"testing"
)

func TestAgree(t *testing.T) {
	alice, bob, carol := must(Load(t.TempDir())), must(Load(t.TempDir())), must(Load(t.TempDir()))
	ab, err := alice.Agree(bob.Key())
	if err != nil {
		t.Fatal(err)
	}
	ba, err := bob.Agree(alice.Key())
	if err != nil {
		t.Fatal(err)
	}
	if len(ab) != 32 || !bytes.Equal(ab, ba) {
		t.Fatal("the two sides don't agree")
	}
	if ac, _ := alice.Agree(carol.Key()); bytes.Equal(ab, ac) {
		t.Error("the same secret with someone else")
	}
	for _, key := range []string{"", "not a key", base64.RawURLEncoding.EncodeToString(make([]byte, 32))} {
		if _, err := alice.Agree(key); err == nil {
			t.Errorf("agreed with %q", key)
		}
	}
}

// The conversion has to give the key that X25519 itself derives from the same seed.
func TestMontgomery(t *testing.T) {
	for i := range 20 {
		seed := bytes.Repeat([]byte{byte(i * 13)}, ed25519.SeedSize)
		hash := sha512.Sum512(seed)
		private, err := ecdh.X25519().NewPrivateKey(hash[:32])
		if err != nil {
			t.Fatal(err)
		}
		public := ed25519.NewKeyFromSeed(seed).Public().(ed25519.PublicKey)
		if !bytes.Equal(montgomery(public), private.PublicKey().Bytes()) {
			t.Fatalf("seed %d converts differently", i)
		}
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}
