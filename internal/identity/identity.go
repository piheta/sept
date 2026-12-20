// Package identity holds the key pair that is a person's account.
package identity

import (
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha512"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"os"
	"path/filepath"
)

type Identity struct {
	private ed25519.PrivateKey
	key     string
}

// Load reads the identity stored in dir, creating one on first use.
func Load(dir string) (*Identity, error) {
	path := filepath.Join(dir, "identity.key")
	seed, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return create(path)
	}
	if err != nil {
		return nil, fmt.Errorf("read identity: %w", err)
	}
	if len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("identity file %s is damaged", path)
	}
	return fromSeed(seed), nil
}

func create(path string) (*Identity, error) {
	seed := make([]byte, ed25519.SeedSize)
	if _, err := rand.Read(seed); err != nil {
		return nil, err
	}
	// O_EXCL: never overwrite a key, it cannot be recovered.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, fmt.Errorf("create identity: %w", err)
	}
	if _, err := f.Write(seed); err != nil {
		f.Close()
		return nil, fmt.Errorf("write identity: %w", err)
	}
	if err := errors.Join(f.Sync(), f.Close()); err != nil {
		return nil, fmt.Errorf("write identity: %w", err)
	}
	return fromSeed(seed), nil
}

func fromSeed(seed []byte) *Identity {
	private := ed25519.NewKeyFromSeed(seed)
	return &Identity{
		private: private,
		key:     base64.RawURLEncoding.EncodeToString(private.Public().(ed25519.PublicKey)),
	}
}

// Key is the public key in the text form used everywhere in the app.
func (i *Identity) Key() string { return i.key }

// Agree returns a secret that only we and the owner of the other key can compute,
// from the same keys that sign. Both sides get the same, so two people can talk
// privately without exchanging anything first.
func (i *Identity) Agree(other string) ([]byte, error) {
	public, ok := decode(other)
	if !ok {
		return nil, errors.New("not a key")
	}
	theirs, err := ecdh.X25519().NewPublicKey(montgomery(public))
	if err != nil {
		return nil, err
	}
	// An Ed25519 key is a scalar that X25519 takes as it is: the first half of the
	// hash of the seed, which both clamp the same way.
	hash := sha512.Sum512(i.private.Seed())
	ours, err := ecdh.X25519().NewPrivateKey(hash[:32])
	if err != nil {
		return nil, err
	}
	return ours.ECDH(theirs) // fails for keys that would make it zero
}

// field is the prime of Curve25519.
var field = new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 255), big.NewInt(19))

// montgomery converts an Ed25519 public key to X25519: u = (1+y)/(1-y). It works on
// public values only, so it doesn't have to take constant time.
func montgomery(public ed25519.PublicKey) []byte {
	le := func(b []byte) []byte {
		out := make([]byte, len(b))
		for i, v := range b {
			out[len(b)-1-i] = v
		}
		return out
	}
	encoded := le(public)
	encoded[0] &= 0x7f // the sign of x
	y := new(big.Int).SetBytes(encoded)
	below := new(big.Int).Sub(big.NewInt(1), y)
	below.Mod(below, field)
	if below.ModInverse(below, field) == nil {
		return make([]byte, 32) // y = 1, which X25519 refuses as zero
	}
	u := new(big.Int).Add(big.NewInt(1), y)
	u.Mul(u, below).Mod(u, field)
	return le(u.FillBytes(make([]byte, 32)))
}

func (i *Identity) SignRaw(message []byte) []byte {
	return ed25519.Sign(i.private, message)
}

func (i *Identity) Sign(context string, parts ...[]byte) []byte {
	return i.SignRaw(frame(context, parts))
}

// decode accepts only the spelling Key produces. Go's decoder skips line breaks,
// which would let one person appear under any number of keys of any length.
func decode(key string) (ed25519.PublicKey, bool) {
	public, err := base64.RawURLEncoding.DecodeString(key)
	ok := err == nil && len(public) == ed25519.PublicKeySize && base64.RawURLEncoding.EncodeToString(public) == key
	return public, ok
}

// ValidKey tells whether key has the form of a public key.
func ValidKey(key string) bool {
	_, ok := decode(key)
	return ok
}

func VerifyRaw(key string, message, sig []byte) bool {
	public, ok := decode(key)
	return ok && ed25519.Verify(public, message, sig)
}

func Verify(key, context string, sig []byte, parts ...[]byte) bool {
	return VerifyRaw(key, frame(context, parts), sig)
}

// frame length-prefixes every part so that no two different inputs can produce
// the same signed bytes.
func frame(context string, parts [][]byte) []byte {
	out := append([]byte(context), 0)
	for _, part := range parts {
		out = binary.BigEndian.AppendUint64(out, uint64(len(part)))
		out = append(out, part...)
	}
	return out
}
