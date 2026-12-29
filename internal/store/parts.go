package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// What is said about a server itself. Each part is about one thing, and the newest entry about it
// counts of those whose author may say that, see roles.go. A server also has a background and a
// text about it, like a profile.
const (
	partName    = "server"   // from entries of kind "server"
	partChannel = "channel/" // and a channel's id, from those of kind "channel"
	partDelete  = "delete/"  // and a message's id, from those of kind "delete"
	PartIcon    = "icon"     // a picture, like a profile picture
	PartOrder   = "order"    // the order of the channels
	PartPin     = "pin/"     // and the id of a message, which is on the server's page unless it's Off
	PartRoles   = "roles"    // see Roles
	partKeep    = "keep/"    // and the type of a list that takes a right, from entries of kind "keep", see keep.go
)

// MaxChannels is how many channels an order can list.
const MaxChannels = 500

func validPart(e Entry) error {
	switch e.Type {
	case PartIcon, PartBackground:
		return validShown(e)
	case PartAbout:
		return validAbout(e.Text)
	case PartOrder:
		return validIDs(e.Order, MaxChannels)
	case PartRoles:
		return e.Roles.validate()
	}
	for _, other := range []string{partName, partChannel, partDelete, partKeep} {
		if e.Type == other || strings.HasSuffix(other, "/") && strings.HasPrefix(e.Type, other) {
			return errors.New("bad part") // that takes an entry of another kind
		}
	}
	if message, pin := strings.CutPrefix(e.Type, PartPin); pin {
		return validTarget(message)
	}
	return nil // later versions may know other parts
}

func validIDs(ids []string, most int) error {
	if len(ids) > most {
		return errors.New("too many ids")
	}
	for _, id := range ids {
		if id == "" || len(id) > 64 {
			return errors.New("bad id")
		}
	}
	return nil
}

// part returns what an entry says about its server, if anything: about what, what that is from then
// on, and the right that it takes. The value is empty if there is none any more, and so is the
// right if everyone can say it.
func (e Entry) part() (part, value, needs string) {
	switch e.Kind {
	case KindServer:
		part, value, needs = partName, e.Name, CanPage
	case KindChannel:
		part, needs = partChannel+e.Channel, CanChannels
		if !e.Off {
			value = asJSON(Channel{Name: e.Name, Kind: e.Type, Write: e.Write})
		}
	case KindDelete:
		part, value, needs = partDelete+e.Target, "on", CanDelete
	case KindPart:
		part = e.Type
		switch {
		case part == PartIcon, part == PartBackground:
			value, _ = e.picture()
			needs = CanPage
		case part == PartAbout:
			value, needs = e.Text, CanPage
		case part == PartOrder:
			value, needs = asJSON(e.Order), CanChannels
		case part == PartRoles:
			value, needs = asJSON(e.Roles), onlyOwner
		case !strings.HasPrefix(part, PartPin): // what our devices tell each other, or something of a later version
			value, needs = e.Text, onlyOwner
		case !e.Off:
			value = "on"
		}
	case KindKeep:
		if e.Type == keepRoles {
			part, needs = partKeep+e.Type, onlyOwner
		} else if strings.HasPrefix(e.Type, keepChannel) {
			part, needs = partKeep+e.Type, CanChannels
		}
	}
	return part, value, needs
}

// asJSON is for what SQLite has to read. It gets that from us, and never what others wrote.
func asJSON(v any) string {
	out, _ := json.Marshal(v) // nothing in there can fail
	return string(out)
}

// applyPart keeps what an entry says about its server. The owner can say everything, and so can we
// in our notes. What only they can say isn't even kept of others. Everyone can delete what they wrote
// themselves. Whether the rest counts is up to weigh.
func (s *Store) applyPart(tx *sql.Tx, server string, e Entry) error {
	part, value, needs := e.part()
	if part == "" { // a list that takes no right
		return nil
	}
	_, err := tx.Exec(`INSERT INTO parts (server, counts, part, at, id, person, needs, value)
		SELECT ?1, needs = '', ?2, ?3, ?4, ?5, needs, ?7 FROM (SELECT iif(?5 = iif(peer = ?8, peer, owner)
			OR ?2 GLOB 'delete/*' AND EXISTS (SELECT 1 FROM messages WHERE server = ?1 AND id = substr(?2, 8) AND author = ?5), '', ?6) AS needs
			FROM servers WHERE id = ?1) WHERE needs <> ?9`,
		server, part, e.SentAt, e.ID, e.Author, needs, value, s.Me(), onlyOwner)
	return err
}

// Pinned returns the pinned messages of a server, the last one that was first.
func (s *Store) Pinned(server string) ([]Message, error) {
	return s.query(selectMessages+inChannel+`
		AND m.id IN (SELECT substr(part, 5) FROM now WHERE server = ?1 AND part GLOB 'pin/*' AND value <> '')
		ORDER BY (SELECT at FROM now n WHERE n.server = ?1 AND n.part = 'pin/' || m.id) DESC LIMIT 100`, server)
}
