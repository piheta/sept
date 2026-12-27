package identity

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"
)

const herWords = "legal winner thank year wave sausage worth useful legal winner thank yellow"

func openWords(t *testing.T, text string) *Words {
	t.Helper()
	w, err := OpenWords(text)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// People have the words on paper, so none of this can ever change.
func TestWords(t *testing.T) {
	// The list and these examples are from the standard.
	if sum := fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(words, "\n")+"\n"))); sum != "2f5eed53a4727b4bf8880d8f3f199efc90e58503646d9ff8eff3a2ed3b24dbda" {
		t.Errorf("another list of words: %s", sum)
	}
	for number, want := range map[string]string{
		"00000000000000000000000000000000": strings.Repeat("abandon ", 11) + "about",
		"7f7f7f7f7f7f7f7f7f7f7f7f7f7f7f7f": herWords,
		"80808080808080808080808080808080": "letter advice cage absurd amount doctor acoustic avoid letter advice cage above",
		"ffffffffffffffffffffffffffffffff": strings.Repeat("zoo ", 11) + "wrong",
	} {
		if b, _ := hex.DecodeString(number); spell(b) != want {
			t.Errorf("%s is %q", number, spell(b))
		}
	}
	hers := openWords(t, herWords)
	if hers.Person != "dEZv0OHdUAFj_bYbQbfCcPESpnV6RcZEUidgCzmwU1U" {
		t.Errorf("she is someone else now: %s", hers.Person)
	}
	if same := openWords(t, "1. Legal\n2. WINNER 3 thank, year wave sausage worth useful legal winner thank yellow. "); same.Person != hers.Person {
		t.Error("it depends on how she writes them")
	}
	if one, other := NewWords(), NewWords(); one == other || openWords(t, one).Person == openWords(t, other).Person {
		t.Errorf("two people got %q", one)
	}
	for text, want := range map[string]string{
		"":                             "it takes 12 words, and these are 0",
		herWords + " legal":            "it takes 12 words, and these are 13",
		"leagl" + herWords[5:]:         `"leagl" isn't one of the words`,
		"winner legal" + herWords[12:]: "one of the words is wrong, or they are in another order",
		strings.Repeat("abandon ", 12): "one of the words is wrong, or they are in another order",
	} {
		if _, err := OpenWords(text); err == nil || err.Error() != want {
			t.Errorf("%q: %v", text, err)
		}
	}
}
