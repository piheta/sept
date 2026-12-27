package invite

import (
	"bytes"
	"cmp"
	"fmt"

	"github.com/piheta/sept/internal/identity"
)

// Key is the secret that all keys of a server come from now. It is the one the
// server started with, until the owner replaces that. The server's id stays the
// one from the first, since that is what every entry is signed for.
type Key struct {
	// N is how many came before it, and At is when it was made. Both are 0 for the
	// first. N can't be more than At, or a stolen device could use up all numbers. The next
	// key is always later, so there is one left for it.
	N  int   `json:"n"`
	At int64 `json:"t"`
	// Secret is empty if the owner replaced it and we got no copy.
	Secret []byte `json:"k,omitempty"`
	// By is the owner's device that made it, unless that is their first. Its signature is
	// in Sig, so that nobody else can lead members to a room of theirs.
	By  string `json:"b,omitempty"`
	Sig []byte `json:"s,omitempty"`
}

const keyContext = "sept-key-v1"

// NewKey makes the key that follows n-1 others, with one of the owner's devices.
func NewKey(by *identity.Identity, server, owner string, n int, at int64) (Key, error) {
	k := Key{N: n, At: at, Secret: NewSecret()}
	if by.Key() != owner {
		k.By = by.Key()
	}
	parts, err := k.parts(server, owner)
	if err == nil {
		k.Sig = by.Sign(keyContext, parts...)
	}
	return k, err
}

// Maker is the device that made the key.
func (k Key) Maker(owner string) string { return cmp.Or(k.By, owner) }

// Valid tells whether that device made this key for a server. Whose it is, is another question.
func (k Key) Valid(server, owner string) bool {
	parts, err := k.parts(server, owner)
	return err == nil && k.N > 0 && int64(k.N) <= k.At && identity.Verify(k.Maker(owner), keyContext, k.Sig, parts...)
}

// Same tells whether two are the same key, also if we don't have the secret of one.
func (k Key) Same(other Key) bool {
	return k.N == other.N && k.At == other.At && bytes.Equal(k.Sig, other.Sig)
}

// parts are what the device signs. The secret is in there as the room it leads to,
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
// not know who had been removed. Two of the same moment only need some order.
func (k Key) Replaces(other Key) bool {
	return cmp.Or(cmp.Compare(k.N, other.N), cmp.Compare(other.At, k.At), bytes.Compare(k.Sig, other.Sig)) > 0
}
