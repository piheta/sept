// Package identity holds the keys of a device, and the lists of devices that people are.
package identity

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

type Identity struct {
	private ed25519.PrivateKey
	key     string
}

const file = "identity.key"

// Erase deletes the identity stored in dir. Nothing brings it back.
func Erase(dir string) error { return os.RemoveAll(filepath.Join(dir, file)) }

// Load reads the identity stored in dir, creating one on first use.
func Load(dir string) (*Identity, error) {
	path := filepath.Join(dir, file)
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

// For returns another identity, for one purpose, that only this device can have.
func (i *Identity) For(purpose string) *Identity { return fromSeed(derive(i.private.Seed(), purpose)) }

// Key is the public key in the text form used everywhere in the app.
func (i *Identity) Key() string { return i.key }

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

// ValidKey tells whether key has the form of a public key, which is also that of all ids of people.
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
