package store

import (
	"bytes"
	"cmp"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"unicode/utf8"

	"github.com/piheta/sept/internal/identity"
)

// Entry kinds. Node and Key only count when the owner wrote them. Channel, Server, most Part
// entries, and Delete for what others wrote, take the owner or a role, see roles.go.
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
	KindKeep    = "keep"
)

const (
	MaxText  = 8000
	MaxName  = 48
	MaxFiles = 10
	maxNodes = 8
	maxBody  = 128 << 10 // fits the longest text and the most files, or a picture
	// maxKeys is the same for a new key. It has a copy for each device, and still fits into a
	// payload with what goes along, see Word.
	maxKeys = 330 << 10
)

// Entry is one thing a member did. Entries are never changed or removed, and a
// server's history is simply the set of all entries, in any order. Which fields
// are used depends on Kind.
type Entry struct {
	// ID is a hash of the entry itself, so nobody can reuse or hijack the id of
	// someone else's message.
	ID string `json:"-"`
	// Device wrote it, and signs it. Author is the person that it belongs to, which can turn
	// out later. So that isn't signed, see devices.go.
	Device string `json:"author"`
	Author string `json:"-"`
	SentAt int64  `json:"at"`
	Kind   string `json:"kind"`

	Name    string `json:"name,omitempty"`    // author's name (text, profile), channel name or server name
	Channel string `json:"channel,omitempty"` // text, channel
	Text    string `json:"text,omitempty"`    // text, edit, profile
	Target  string `json:"target,omitempty"`  // edit, delete, react; the quoted message for text
	Emote   string `json:"emote,omitempty"`   // react
	Off     bool   `json:"off,omitempty"`     // react: withdrawn, channel: deleted, part: no longer pinned, keep: not all of it
	Type    string `json:"type,omitempty"`    // channel: "text", "voice" or what later versions have; profile, part: which part; keep: of what
	Files   []File `json:"files,omitempty"`   // text; profile, part: the moving version of a picture
	Data    []byte `json:"data,omitempty"`    // profile, part: a picture
	// Nodes is where the server is from now on, as [token@]host:port. So far it is
	// only ever on the first of them.
	Nodes []string `json:"nodes,omitempty"`
	// Order is the ids of a server's channels, in the order that they are shown in.
	Order []string `json:"order,omitempty"`
	// Write is the ids of the roles that can write in a channel, besides the owner. If it's nil,
	// everyone can.
	Write []string `json:"write,omitzero"`
	// Roles are those of the server, see roles.go.
	Roles *Roles `json:"roles,omitempty"`
	// Keep is the ids of entries that stay, see keep.go.
	Keep []string `json:"keep,omitempty"`
	// Key is the server's new key, see key.go.
	Key *KeyChange `json:"key,omitempty"`
	// Seal is what others seal things for this device with (identity.SealKey), and Devices
	// whose it is, if they have several. Both are for PartDevice.
	Seal    []byte         `json:"seal,omitempty"`
	Devices *identity.List `json:"devices,omitempty"`

	// Sum is the hash of the entry's content, if it has one. Gone means that we don't have
	// that any more.
	Sum  []byte `json:"sum,omitempty"`
	Gone bool   `json:"-"`
}

// content is what an entry says. Only its hash is signed, so everyone can drop it and still
// have the entry, see Sweep. Up to 0.8, entries had these fields themselves.
type content struct {
	Salt    []byte            `json:"salt,omitempty"` // or a short text could be guessed from the hash
	Text    string            `json:"text,omitempty"`
	Files   []File            `json:"files,omitempty"`
	Data    []byte            `json:"data,omitempty"`
	Seal    []byte            `json:"seal,omitempty"`
	Devices *identity.List    `json:"devices,omitempty"`
	Copies  map[string][]byte `json:"copies,omitempty"`
}

// swap puts another content into an entry, and returns the one that it had.
func (e *Entry) swap(c content) content {
	old := content{Text: e.Text, Files: e.Files, Data: e.Data, Seal: e.Seal, Devices: e.Devices}
	e.Text, e.Files, e.Data, e.Seal, e.Devices = c.Text, c.Files, c.Data, c.Seal, c.Devices
	if e.Key != nil {
		key := *e.Key
		old.Copies, key.Copies = key.Copies, c.Copies
		e.Key = &key
	}
	return old
}

// Signed is an entry as it travels: the exact bytes that were signed, so any
// member can pass on anyone's entries and the signature still holds.
type Signed struct {
	Body []byte `json:"b"`
	Sig  []byte `json:"s"`
	// Content belongs to Entry.Sum. It is missing if nobody needs it any more.
	Content []byte `json:"c,omitempty"`
}

func (s Signed) Size() int { return len(s.Body) + len(s.Sig) + len(s.Content) }

const entryContext = "sept-entry-v1"

func (e Entry) fits(s Signed) bool {
	size := len(s.Body) + len(s.Content)
	return size <= maxBody || e.Kind == KindKey && size <= maxKeys
}

func sign(id *identity.Identity, server string, e Entry) (s Signed, err error) {
	c := e.swap(content{})
	if !reflect.DeepEqual(c, content{}) {
		c.Salt = make([]byte, 16)
		rand.Read(c.Salt)
		if s.Content, err = json.Marshal(c); err != nil {
			return Signed{}, err
		}
		sum := sha256.Sum256(s.Content)
		e.Sum = sum[:]
	}
	if s.Body, err = json.Marshal(e); err != nil {
		return Signed{}, err
	}
	if !e.fits(s) { // everything else has limits of its own
		return Signed{}, errors.New("there are too many people in this server for that")
	}
	s.Sig = id.Sign(entryContext, []byte(server), s.Body)
	return s, nil
}

// parse reads an entry without checking who signed it.
func parse(s Signed) (e Entry, err error) {
	if err := json.Unmarshal(s.Body, &e); err != nil {
		return e, err
	}
	// The database looks for its kind like that, see whose and isKey. So there can't be another one in there.
	if kind := []byte(`"kind":"`); bytes.Count(s.Body, kind) != 1 || !bytes.Contains(s.Body, append(kind, e.Kind+`"`...)) {
		return e, errors.New("odd kind")
	}
	if len(e.Sum) == 0 {
		return e, nil
	}
	var c content
	if e.Gone = len(s.Content) == 0; !e.Gone {
		if sum := sha256.Sum256(s.Content); !bytes.Equal(sum[:], e.Sum) {
			return e, errors.New("that isn't its content")
		}
		err = json.Unmarshal(s.Content, &c)
	}
	e.swap(c)
	return e, err
}

// ID returns the id of the entry without checking anything about it.
func (s Signed) ID(server string) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%s\x00%s", server, s.Body))
	return base64.RawURLEncoding.EncodeToString(sum[:16])
}

// open verifies a signed entry and checks that its contents make sense.
func open(server string, s Signed) (Entry, error) {
	e, err := parse(s)
	if err != nil {
		return Entry{}, fmt.Errorf("malformed entry: %w", err)
	}
	if !e.fits(s) {
		return Entry{}, errors.New("entry too large")
	}
	if !identity.Verify(e.Device, entryContext, s.Sig, []byte(server), s.Body) {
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
		if len(e.Files) == 0 && !e.Gone {
			return validText(e.Text)
		}
		if err := validFiles(e.Files); err != nil {
			return err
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
		if e.Channel == "" || len(e.Channel) > 64 || len(e.Type) > 64 {
			return errors.New("bad channel")
		}
		return cmp.Or(validIDs(e.Write, MaxRoles), validName(e.Name))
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
		if e.Key == nil || e.Key.N < 1 || int64(e.Key.N) > e.SentAt || e.Key.At != e.SentAt {
			return errors.New("bad key")
		}
	case KindProfile:
		if e.Type == PartPicture || e.Type == PartBackground {
			return validShown(e)
		}
		// Only pictures are checked, so only they may carry a picture or a file.
		// Later versions may add parts of text.
		if len(e.Data) > 0 || len(e.Files) > 0 {
			return errors.New("only pictures can carry data")
		}
		if len(e.Seal) > maxSeal {
			return errors.New("bad seal")
		}
		if e.Type == PartAbout {
			return validAbout(e.Text)
		}
	case KindPart:
		return validPart(e)
	case KindKeep:
		return validKeep(e)
	}
	// Unknown kinds are kept and passed on, so newer versions of the app can
	// add features without older ones breaking the log.
	return nil
}

func validFiles(files []File) error {
	if len(files) > MaxFiles {
		return fmt.Errorf("a message can have at most %d files", MaxFiles)
	}
	for _, f := range files {
		if err := f.Check(); err != nil {
			return err
		}
	}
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
