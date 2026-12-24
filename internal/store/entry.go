package store

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/piheta/sept/internal/identity"
)

// Entry kinds. Channel, Server, Node, Key and Part entries only count when the
// owner wrote them.
const (
	KindText    = "text"
	KindEdit    = "edit"
	KindDelete  = "delete"
	KindReact   = "react"
	KindChannel = "channel"
	KindServer  = "server"
	KindNode    = "node"
	KindKey     = "key"
	KindProfile = "profile"
	KindPart    = "part"
)

const (
	MaxText  = 8000
	MaxName  = 48
	MaxFiles = 10
	maxNodes = 8
	maxBody  = 128 << 10 // fits the longest text and the most files, or a picture
)

// Entry is one thing a member did. Entries are never changed or removed, and a
// server's history is simply the set of all entries, in any order. Which fields
// are used depends on Kind.
type Entry struct {
	// ID is a hash of the entry itself, so nobody can reuse or hijack the id of
	// someone else's message.
	ID     string `json:"-"`
	Author string `json:"author"`
	SentAt int64  `json:"at"`
	Kind   string `json:"kind"`

	Name    string `json:"name,omitempty"`    // author's name (text, profile), channel name or server name
	Channel string `json:"channel,omitempty"` // text, channel
	Text    string `json:"text,omitempty"`    // text, edit, profile
	Target  string `json:"target,omitempty"`  // edit, delete, react; the quoted message for text
	Emote   string `json:"emote,omitempty"`   // react
	Off     bool   `json:"off,omitempty"`     // react: withdrawn, channel: deleted
	Type    string `json:"type,omitempty"`    // channel: "text" or "voice"; profile, part: which part
	Files   []File `json:"files,omitempty"`   // text; profile, part: the moving version of a picture
	Data    []byte `json:"data,omitempty"`    // profile, part: a picture
	// Nodes is where the server is from now on, as [token@]host:port. So far it is
	// only ever on the first of them.
	Nodes []string `json:"nodes,omitempty"`
	// Order is the ids of a server's channels, in the order the owner put them.
	Order []string `json:"order,omitempty"`
	// Key is the server's new key, see key.go.
	Key *KeyChange `json:"key,omitempty"`
}

// Signed is an entry as it travels: the exact bytes that were signed, so any
// member can pass on anyone's entries and the signature still holds.
type Signed struct {
	Body []byte `json:"b"`
	Sig  []byte `json:"s"`
}

const entryContext = "sept-entry-v1"

func sign(id *identity.Identity, server string, e Entry) (Signed, error) {
	body, err := json.Marshal(e)
	if err == nil && len(body) > maxBody { // everything else has limits of its own
		err = errors.New("there are too many people in this server for that")
	}
	if err != nil {
		return Signed{}, err
	}
	return Signed{Body: body, Sig: id.Sign(entryContext, []byte(server), body)}, nil
}

// ID returns the id of the entry without checking anything about it.
func (s Signed) ID(server string) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%s\x00%s", server, s.Body))
	return base64.RawURLEncoding.EncodeToString(sum[:16])
}

// open verifies a signed entry and checks that its contents make sense.
func open(server string, s Signed) (Entry, error) {
	if len(s.Body) > maxBody {
		return Entry{}, errors.New("entry too large")
	}
	var e Entry
	if err := json.Unmarshal(s.Body, &e); err != nil {
		return Entry{}, fmt.Errorf("malformed entry: %w", err)
	}
	if !identity.Verify(e.Author, entryContext, s.Sig, []byte(server), s.Body) {
		return Entry{}, errors.New("bad signature")
	}
	e.ID = s.ID(server)
	return e, e.validate()
}

func (e Entry) validate() error {
	if e.SentAt < 0 {
		return errors.New("bad time")
	}
	if utf8.RuneCountInString(e.Name) > MaxName {
		return errors.New("name too long")
	}
	switch e.Kind {
	case KindText:
		if e.Channel == "" || len(e.Channel) > 64 || len(e.Target) > 64 {
			return errors.New("bad channel or quote")
		}
		if len(e.Files) == 0 {
			return validText(e.Text)
		}
		if len(e.Files) > MaxFiles {
			return fmt.Errorf("a message can have at most %d files", MaxFiles)
		}
		for _, f := range e.Files {
			if err := f.Check(); err != nil {
				return err
			}
		}
		return validLength(e.Text)
	case KindEdit:
		if err := validTarget(e.Target); err != nil {
			return err
		}
		return validLength(e.Text) // it may be empty next to files
	case KindDelete:
		return validTarget(e.Target)
	case KindReact:
		if e.Emote == "" || len(e.Emote) > 64 {
			return errors.New("bad emote")
		}
		return validTarget(e.Target)
	case KindChannel:
		if e.Channel == "" || len(e.Channel) > 64 || (e.Type != "text" && e.Type != "voice") {
			return errors.New("bad channel")
		}
		return validName(e.Name)
	case KindServer:
		return validName(e.Name)
	case KindNode:
		// Later versions may know addresses that we don't, see Entry.node.
		if len(e.Nodes) == 0 || len(e.Nodes) > maxNodes {
			return errors.New("bad number of nodes")
		}
		for _, node := range e.Nodes {
			if len(node) > maxAddress {
				return errors.New("node address too long")
			}
		}
	case KindKey:
		if e.Key == nil || e.Key.N < 1 {
			return errors.New("bad key")
		}
		if _, self := e.Key.Removed[e.Author]; self {
			return errors.New("the owner can't be removed")
		}
	case KindProfile:
		if e.Type == PartPicture || e.Type == PartBackground {
			if err := validPicture(e.Data); err != nil {
				return err
			}
			return validMoving(e.Data, e.Files)
		}
		// Only pictures are checked, so only they may carry a picture or a file.
		// Later versions may add parts of text.
		if len(e.Data) > 0 || len(e.Files) > 0 {
			return errors.New("only pictures can carry data")
		}
		if e.Type == PartAbout {
			return validAbout(e.Text)
		}
	case KindPart:
		return validPart(e)
	}
	// Unknown kinds are kept and passed on, so newer versions of the app can
	// add features without older ones breaking the log.
	return nil
}

func validTarget(target string) error {
	if target == "" || len(target) > 64 {
		return errors.New("bad target")
	}
	return nil
}

func validText(text string) error {
	if strings.TrimSpace(text) == "" {
		return errors.New("the message is empty")
	}
	return validLength(text)
}

func validLength(text string) error {
	if utf8.RuneCountInString(text) > MaxText {
		return fmt.Errorf("the message is longer than %d characters", MaxText)
	}
	return nil
}

func validName(name string) error {
	if strings.TrimSpace(name) == "" {
		return errors.New("enter a name")
	}
	if utf8.RuneCountInString(name) > MaxName {
		return fmt.Errorf("names can be at most %d characters", MaxName)
	}
	return nil
}

// CleanName trims a name and checks it is usable.
func CleanName(name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	return name, validName(name)
}

// order sorts an author's entries, oldest first, the same way on every device.
func (e Entry) order() string { return fmt.Sprintf("%016x %s", e.SentAt, e.ID) }
