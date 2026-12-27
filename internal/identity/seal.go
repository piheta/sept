package identity

import (
	"crypto/hkdf"
	"crypto/hpke"
	"crypto/sha256"
	"encoding/binary"
	"errors"
)

// What only one device may read is sealed for it (HPKE, RFC 9180). Its key for that comes
// from the same seed as the one that signs, but neither says anything about the other.
// Opening it takes breaking both X25519 and ML-KEM-768. No quantum computer is known to
// do the second.

const sealContext = "sept-seal-v1"

func (i *Identity) sealing() (hpke.PrivateKey, error) {
	return hpke.MLKEM768X25519().DeriveKeyPair(derive(i.private.Seed(), sealContext))
}

// derive returns another secret from one, for one purpose.
func derive(secret []byte, purpose string) []byte {
	out, err := hkdf.Key(sha256.New, secret, nil, purpose, sha256.Size)
	if err != nil {
		panic(err) // only fails for absurd sizes
	}
	return out
}

// SealKey is what others seal things for us with. It starts with the kind of key, so that
// there can be others one day.
func (i *Identity) SealKey() []byte {
	key, err := i.sealing()
	if err != nil {
		panic(err) // only fails for absurd sizes
	}
	kind := binary.BigEndian.AppendUint16(nil, key.KEM().ID())
	return append(kind, key.PublicKey().Bytes()...)
}

// SealFor seals something for the device with this SealKey. It only opens for the same
// purpose.
func SealFor(key []byte, purpose string, data []byte) ([]byte, error) {
	if len(key) < 2 {
		return nil, errors.New("not a key")
	}
	kem, err := hpke.NewKEM(binary.BigEndian.Uint16(key))
	if err != nil {
		return nil, err
	}
	public, err := kem.NewPublicKey(key[2:])
	if err != nil {
		return nil, err
	}
	return hpke.Seal(public, hpke.HKDFSHA256(), hpke.ChaCha20Poly1305(), []byte(purpose), data)
}

// Unseal opens what was sealed for us.
func (i *Identity) Unseal(purpose string, sealed []byte) ([]byte, error) {
	key, err := i.sealing()
	if err != nil {
		return nil, err
	}
	return hpke.Open(key, hpke.HKDFSHA256(), hpke.ChaCha20Poly1305(), []byte(purpose), sealed)
}
