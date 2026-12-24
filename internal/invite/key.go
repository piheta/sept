package invite

import (
	"fmt"

	"github.com/piheta/sept/internal/identity"
)

// Key is the secret that all keys of a server come from now. It is the one the
// server started with, until the owner replaces that. The server's id stays the
// one from the first, since that is what every entry is signed for.
type Key struct {
	// N is how many came before it, and At is when it was made. Both are 0 for the
	// first.
	N  int   `json:"n"`
	At int64 `json:"t"`
	// Secret is empty if the owner replaced it and we got no copy.
	Secret []byte `json:"k,omitempty"`
	// Sig is the owner's, so that nobody else can lead members to a room of theirs.
	Sig []byte `json:"s,omitempty"`
}

const keyContext = "sept-key-v1"

// NewKey makes the key that follows n-1 others.
func NewKey(owner *identity.Identity, server string, n int, at int64) (Key, error) {
	k := Key{N: n, At: at, Secret: NewSecret()}
	parts, err := k.parts(server, owner.Key())
	if err == nil {
		k.Sig = owner.Sign(keyContext, parts...)
	}
	return k, err
}

// Valid tells whether the owner of a server made this key for it.
func (k Key) Valid(server, owner string) bool {
	parts, err := k.parts(server, owner)
	return err == nil && k.N > 0 && identity.Verify(owner, keyContext, k.Sig, parts...)
}

// parts are what the owner signs. The secret is in there as the room it leads to,
// because everyone who was in the server sees the signature.
func (k Key) parts(server, owner string) ([][]byte, error) {
	keys, err := Derive(k.Secret, owner)
	if err != nil {
		return nil, err
	}
	return [][]byte{[]byte(server), fmt.Appendf(nil, "%d %d", k.N, k.At), []byte(keys.Room())}, nil
}

// Replaces tells whether k counts instead of other. If two followed the same one,
// the first does: the other was made on an old copy of the owner's app, which may
// not know who had been removed.
func (k Key) Replaces(other Key) bool {
	return k.N > other.N || (k.N == other.N && k.At < other.At)
}

// Handing are the keys that seal a server's new secret for one person, if k are
// those of the owner's private chat with them.
func (k *Keys) Handing(server string) (*Keys, error) {
	return Derive(k.derive("server "+server, secretSize), "")
}
