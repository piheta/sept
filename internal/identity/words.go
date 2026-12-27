package identity

import (
	"crypto/mldsa"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/crypto/argon2"
)

// Twelve words show that someone is still the same person after they lost all their devices. They
// are made on the first one, written down on paper, and forgotten. The list and the way they stand
// for a number are those of BIP 39, so that others have tried them for long: no two words start
// with the same four letters, and of all mistakes that leave twelve words from the list, one in
// sixteen goes unnoticed.
//
// A key that signs comes from the words, and the id of whoever has them is its hash. So the words
// alone say who someone is, and nobody can give words to a person who has none, or others to one
// who has some. But then that key can never be replaced, as a device can. So it's of a kind that no
// quantum computer is known to break.
//
// None of this can ever change, or the words that people have wouldn't work any more.

//go:embed words.txt
var wordList string

var words = strings.Fields(wordList)

const (
	wordCount = 12
	wordBits  = 11
	checkBits = 4
)

// NewWords returns twelve words that nobody had before.
func NewWords() string {
	number := make([]byte, 16)
	rand.Read(number)
	return spell(number)
}

func spell(number []byte) string {
	check := sha256.Sum256(number)
	rest := new(big.Int).SetBytes(append(slices.Clone(number), check[0]))
	rest.Rsh(rest, 8-checkBits)
	out, word := make([]string, wordCount), new(big.Int)
	for i := range out {
		out[len(out)-1-i] = words[word.And(rest, big.NewInt(1<<wordBits-1)).Int64()]
		rest.Rsh(rest, wordBits)
	}
	return strings.Join(out, " ")
}

// seedOf returns what the key of someone's words comes from. It takes long on purpose, for whoever
// saw some of the words and tries the rest.
func seedOf(text string) ([]byte, error) {
	said := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) })
	rest := new(big.Int)
	for _, word := range said {
		i, found := slices.BinarySearch(words, word)
		if !found {
			return nil, fmt.Errorf("%q isn't one of the words", word)
		}
		rest.Or(rest.Lsh(rest, wordBits), big.NewInt(int64(i)))
	}
	if len(said) != wordCount {
		return nil, fmt.Errorf("it takes %d words, and these are %d", wordCount, len(said))
	}
	number := rest.Rsh(rest, checkBits).FillBytes(make([]byte, 16))
	if spell(number) != strings.Join(said, " ") {
		return nil, errors.New("one of the words is wrong, or they are in another order")
	}
	return argon2.IDKey(number, []byte("sept-words-v1"), 3, 64<<10, 4, 32), nil
}

// Words is the key that someone's words stand for. What it says about devices counts more than what
// those say about each other, see Link.
type Words struct {
	Person string // who has them
	signer *mldsa.PrivateKey
}

// The key of someone's words starts with its kind, by its number in TLS. So there can be others
// one day.
const (
	mldsa65  = 0x0905
	wordsKey = 2 + mldsa.MLDSA65PublicKeySize
)

func (w *Words) key() []byte {
	return append(binary.BigEndian.AppendUint16(nil, mldsa65), w.signer.PublicKey().Bytes()...)
}

func personOf(key []byte) string {
	sum := sha256.Sum256(frame("sept-person-v1", [][]byte{key}))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// OpenWords returns the key of someone's words, or says what is wrong with those.
func OpenWords(text string) (*Words, error) {
	seed, err := seedOf(text)
	if err != nil {
		return nil, err
	}
	signer, err := mldsa.NewPrivateKey(mldsa.MLDSA65(), derive(seed, "sept-words-sign-v1"))
	if err != nil {
		return nil, err
	}
	w := &Words{signer: signer}
	w.Person = personOf(w.key())
	return w, nil
}

// Add puts a device on the list of whoever has the words. If they were used more than once, what
// they said with the later date counts more, see settled.
func (w *Words) Add(device *Identity, at int64) Link {
	link := Link{By: w.Person, At: at, Add: device.Key(), Yes: device.Join(w.Person), Words: w.key()}
	link.write()
	link.Sig, _ = w.signer.Sign(nil, link.signed(w.Person), nil) // only fails for other options
	return link
}

// signedByWords tells whether the key that a link has is that of the person's words, and signed it.
func (l Link) signedByWords(person string) bool {
	if len(l.Words) != wordsKey || binary.BigEndian.Uint16(l.Words) != mldsa65 || personOf(l.Words) != person {
		return false
	}
	key, err := mldsa.NewPublicKey(mldsa.MLDSA65(), l.Words[2:])
	return err == nil && mldsa.Verify(key, l.signed(person), l.Sig, nil) == nil
}
