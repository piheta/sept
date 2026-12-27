// Package store keeps everything the app knows on this device, in SQLite.
package store

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	_ "github.com/ncruces/go-sqlite3/driver"

	"github.com/piheta/sept/internal/identity"
	"github.com/piheta/sept/internal/invite"
)

//go:embed schema.sql
var schema string

type Store struct {
	db *sql.DB
	id *identity.Identity
	me atomic.Pointer[string] // see Me
}

// Up to 0.8 the database was sept.db. This version would change that for good, but the
// updater brings 0.8 back if this one doesn't start. So we work on a copy, see takeOver.
const (
	database = "sept-2.db"
	before   = "sept.db"
	keepOld  = 30 * 24 * time.Hour
)

func Open(dir string, id *identity.Identity) (*Store, error) {
	path := filepath.Join(dir, database)
	if err := takeOver(filepath.Join(dir, before), path); err != nil {
		return nil, fmt.Errorf("copy database: %w", err)
	}
	db, err := connect(path)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	s := &Store{db: db, id: id}
	if err := s.prepare(); err != nil {
		db.Close()
		return nil, fmt.Errorf("prepare database: %w", err)
	}
	return s, nil
}

func connect(path string) (*sql.DB, error) {
	file := url.URL{Scheme: "file", Opaque: url.PathEscape(filepath.ToSlash(path))}
	// secure_delete, because what is deleted has to be gone from the file as well.
	return sql.Open("sqlite3", file.String()+"?_pragma=busy_timeout(10000)&_pragma=journal_mode(wal)&_pragma=foreign_keys(on)&_pragma=secure_delete(on)&_txlock=immediate")
}

// takeOver copies the old database at every start, until this version has shown that it
// works, see Settle. The old one then stays for a month, in case something didn't come along.
func takeOver(old, path string) error {
	info, err := os.Stat(old)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	db, err := connect(path)
	if err != nil {
		return err
	}
	var settled bool
	if err := errors.Join(db.QueryRow(`PRAGMA application_id`).Scan(&settled), db.Close()); err != nil {
		return err
	}
	if settled {
		if time.Since(info.ModTime()) > keepOld {
			_ = discard(old) // or at the next start
		}
		return nil
	}
	part := path + ".part" // it only gets its name once all of it is on the disk
	if err := errors.Join(discard(path), discard(part)); err != nil {
		return err
	}
	if db, err = connect(old); err != nil {
		return err
	}
	_, err = db.Exec(`VACUUM INTO ?`, part)
	if err := errors.Join(err, db.Close()); err != nil {
		return err
	}
	f, err := os.OpenFile(part, os.O_RDWR, 0) // Windows only syncs what could be written to
	if err != nil {
		return err
	}
	if err := errors.Join(f.Sync(), f.Close()); err != nil {
		return err
	}
	now := time.Now()
	_ = os.Chtimes(old, now, now) // the month begins
	return os.Rename(part, path)
}

// discard deletes a database.
func discard(path string) error {
	for _, end := range []string{"-wal", "-shm", ""} {
		if err := os.Remove(path + end); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// Erase deletes the databases in dir.
func Erase(dir string) error {
	return errors.Join(discard(filepath.Join(dir, database)), discard(filepath.Join(dir, database+".part")), discard(filepath.Join(dir, before)))
}

// Settle is for once this version has shown that it works. From then on the old database
// doesn't count any more.
func (s *Store) Settle() error {
	_, err := s.db.Exec(`PRAGMA application_id = 1`)
	return err
}

// prepare creates the tables, and brings along a database from another version
// of the app. An older one kept entries it didn't understand, so they are applied
// now. That also goes for someone who went back to an older version for a while,
// so everything here may run again on the same database.
func (s *Store) prepare() error {
	// 1 added profiles, 2 GIFs in them, 3 moving to another node, 4 parts of
	// servers, 5 only known parts of profiles, 6 new keys, 7 people with several devices
	const current = 7
	var version int
	if err := s.db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return err
	}
	return s.tx(func(tx *sql.Tx) error {
		if version == 1 {
			if _, err := tx.Exec(`DROP TABLE profiles; ALTER TABLE own_profile ADD COLUMN file BLOB`); err != nil {
				return err
			}
		}
		for _, column := range []string{
			"servers ADD node_ord TEXT NOT NULL DEFAULT ''",
			"servers ADD peer TEXT NOT NULL DEFAULT ''",
			"servers ADD request INTEGER NOT NULL DEFAULT 0",
			"servers ADD knock TEXT NOT NULL DEFAULT ''",
			"servers ADD knocked INTEGER NOT NULL DEFAULT 0",
			"servers ADD offer TEXT NOT NULL DEFAULT ''",
			"servers ADD key BLOB",
			"servers ADD key_n INTEGER NOT NULL DEFAULT 0",
			"servers ADD key_at INTEGER NOT NULL DEFAULT 0",
			"servers ADD key_sig BLOB",
			"members ADD until INTEGER",
			"servers ADD home TEXT NOT NULL DEFAULT ''",
			"servers ADD key_by TEXT NOT NULL DEFAULT ''",
			"servers ADD key_ord TEXT NOT NULL DEFAULT ''",
			"members ADD links TEXT NOT NULL DEFAULT ''",
			"entries ADD person TEXT NOT NULL DEFAULT ''",
			"entries ADD gone INTEGER NOT NULL DEFAULT 0",
			"entries ADD content BLOB",
			"left_rooms DROP word",
		} {
			var due bool
			words := strings.Fields(column)
			if err := tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM pragma_table_info(?1))
				AND ?3 = EXISTS (SELECT 1 FROM pragma_table_info(?1) WHERE name = ?2)`,
				words[0], words[2], words[1] == "DROP").Scan(&due); err != nil {
				return err
			}
			if due {
				if _, err := tx.Exec(`ALTER TABLE ` + column); err != nil {
					return err
				}
			}
		}
		if _, err := tx.Exec(schema); err != nil {
			return err
		}
		me, err := setting(tx, "person")
		if err != nil {
			return err
		}
		me = cmp.Or(me, s.id.Key())
		if s.me.Store(&me); version == current {
			return nil
		}
		// Before 5, profiles kept parts that nothing checked, and data next to the
		// about text. Either could stand in for someone's picture. Before 7, nobody could
		// open the knocks that we make now.
		if _, err := tx.Exec(`UPDATE entries SET person = author WHERE person = '';
			UPDATE servers SET knocked = 0;
			DELETE FROM profiles WHERE part NOT IN ('picture', 'background', 'about');
			UPDATE profiles SET data = NULL, file = NULL WHERE part = 'about'`); err != nil {
			return err
		}
		if err := s.replay(tx, `instr(body, CAST('"profile"' AS BLOB)) OR instr(body, CAST('"node"' AS BLOB))
			OR instr(body, CAST('"part"' AS BLOB)) OR `+isKey); err != nil {
			return err
		}
		_, err = tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, current))
		return err
	})
}

func (s *Store) Close() error { return s.db.Close() }

// tx runs f in a transaction.
func (s *Store) tx(f func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(context.Background(), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := f(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// Name is the name the user picked, or "" if they have not yet.
func (s *Store) Name() (string, error) {
	var name string
	err := s.db.QueryRow(`SELECT name FROM profile`).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return name, err
}

func (s *Store) SetName(name string) error {
	return s.tx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`INSERT INTO profile (id, name) VALUES (1, ?1) ON CONFLICT DO UPDATE SET name = ?1`, name); err != nil {
			return err
		}
		_, err := tx.Exec(`UPDATE members SET name = ? WHERE key = ?`, name, s.Me())
		return err
	})
}

type Server struct {
	ID     string
	Name   string
	Node   string
	Owner  string
	Secret []byte     // the first, see invite.Key
	Key    invite.Key // the one it uses now
	// Removed means that the owner removed us. Nothing else of the server is left here.
	Removed bool
	// Cursor is how far we have read what the node stored, and Storage says in
	// which of its databases.
	Storage string
	Cursor  int64
	// Peer is the other person in a private chat, which is otherwise empty. See
	// chats.go for the rest.
	Peer    string
	Request bool
	Knock   string
	Knocked bool
	Offer   string
}

// Out tells whether the owner replaced the key and we got no copy of the new one.
func (v Server) Out() bool { return v.Key.N > 0 && len(v.Key.Secret) == 0 }

func (s *Store) Servers() ([]Server, error) { return s.servers(s.db, `ORDER BY joined_at, rowid`) }

func (s *Store) Server(id string) (Server, error) {
	found, err := s.servers(s.db, `WHERE id = ?`, id)
	if err != nil {
		return Server{}, err
	}
	if len(found) == 0 {
		return Server{}, errors.New("that server is gone")
	}
	return found[0], nil
}

// querier is the database, or a transaction in it.
type querier interface {
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

// servers reads those that a condition picks. In there, ?1 is us.
func (s *Store) servers(db querier, which string, args ...any) ([]Server, error) {
	rows, err := db.Query(`SELECT id, name, node, owner, secret, iif(key_n = 0, secret, key), key_n, key_at, key_by, key_sig,
			EXISTS (SELECT 1 FROM members m WHERE m.server = v.id AND m.key = ?1 AND until IS NOT NULL),
			storage, cursor, peer, request, knock, knocked, offer
		FROM servers v `+which, append([]any{s.Me()}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Server
	for rows.Next() {
		var v Server
		if err := rows.Scan(&v.ID, &v.Name, &v.Node, &v.Owner, &v.Secret, &v.Key.Secret, &v.Key.N, &v.Key.At, &v.Key.By, &v.Key.Sig,
			&v.Removed, &v.Storage, &v.Cursor, &v.Peer, &v.Request, &v.Knock, &v.Knocked, &v.Offer); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

var ErrAlreadyJoined = errors.New("you're already in this server")

func (s *Store) AddServer(v Server) error {
	return s.tx(func(tx *sql.Tx) error { return s.addServer(tx, v) })
}

func (s *Store) addServer(tx *sql.Tx, v Server) error {
	joined := time.Now().UnixMilli()
	if v.Request || v.Knock != "" {
		joined = 0 // everything counts as new, also what came before we knew about the chat
	}
	res, err := tx.Exec(`INSERT OR IGNORE INTO servers (id, name, node, owner, secret, key, key_n, key_at, key_by, key_sig, joined_at, peer, request, knock)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		v.ID, v.Name, v.Node, v.Owner, append([]byte{}, v.Secret...), v.Key.Secret, v.Key.N, v.Key.At, v.Key.By, v.Key.Sig, joined, v.Peer, v.Request, v.Knock)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrAlreadyJoined
	}
	if _, err := tx.Exec(`INSERT INTO members (server, key, name) SELECT ?, ?, name FROM profile`, v.ID, s.Me()); err != nil {
		return err
	}
	var lists []identity.List
	if v.Peer != "" {
		if lists, err = s.addPeer(tx, v); err != nil {
			return err
		}
	}
	own, err := s.own(tx)
	if err != nil {
		return err
	}
	return s.settle(tx, v.ID, append(lists, own)...)
}

// RemoveServer forgets a server and all of its history on this device.
func (s *Store) RemoveServer(id string) error {
	_, err := s.db.Exec(`DELETE FROM servers WHERE id = ?`, id)
	return err
}

// Scrub empties the database's log. What was deleted could be read there until
// something else took its place.
func (s *Store) Scrub() error {
	_, err := s.db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	return err
}

// SetCursor doesn't undo the mark that the server moved, see Before.
func (s *Store) SetCursor(server, storage string, n int64) error {
	_, err := s.db.Exec(`UPDATE servers SET storage = CASE storage WHEN ?1 || ?2 THEN storage ELSE ?2 END, cursor = ?3 WHERE id = ?4`,
		Before, storage, n, server)
	return err
}

type Member struct {
	Key, Name string
	Profile   Profile
	Removed   bool // by the owner
}

// Members lists everyone in a server, and who isn't any more. People look the same
// in all servers, even if their latest changes only arrived in one of them yet. Those
// without a name are only known from a list of devices so far.
func (s *Store) Members(server string) ([]Member, error) {
	rows, err := s.db.Query(`SELECT key, name,
			coalesce((SELECT value FROM profiles p WHERE p.key = m.key AND part = 'picture' ORDER BY ord DESC LIMIT 1), ''),
			coalesce((SELECT value FROM profiles p WHERE p.key = m.key AND part = 'background' ORDER BY ord DESC LIMIT 1), ''),
			coalesce((SELECT value FROM profiles p WHERE p.key = m.key AND part = 'about' ORDER BY ord DESC LIMIT 1), ''),
			until IS NOT NULL
		FROM members m WHERE server = ? AND (name <> '' OR until IS NOT NULL) ORDER BY name COLLATE NOCASE, key`, server)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Member
	for rows.Next() {
		var m Member
		if err := rows.Scan(&m.Key, &m.Name, &m.Profile.Picture, &m.Profile.Background, &m.Profile.About, &m.Removed); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// NameOf returns a member's name, or "" if we don't know them or they were removed.
func (s *Store) NameOf(server, key string) (string, error) {
	var name string
	err := s.db.QueryRow(`SELECT name FROM members WHERE server = ? AND key = ? AND until IS NULL`, server, key).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return name, err
}

func (s *Store) SetMember(server, key, name string) error {
	_, err := s.db.Exec(`INSERT INTO members (server, key, name) VALUES (?1, ?2, ?3)
		ON CONFLICT DO UPDATE SET name = ?3 WHERE name <> ?3`, server, key, name)
	return err
}

type Channel struct {
	ID       string
	Name     string
	Kind     string
	Unread   int
	Mentions int
}

// MentionOf is how a message refers to a person: @[name](key).
func MentionOf(key string) string { return "](" + key + ")" }

// known are the channels c that we can show, in SQL. Later versions may have other kinds.
const known = `NOT c.deleted AND c.kind IN ('text', 'voice')`

func (s *Store) Channels(server string) ([]Channel, error) {
	rows, err := s.db.Query(`
		SELECT c.id, c.name, c.kind, COUNT(m.arrival), COUNT(m.arrival) FILTER (WHERE instr(m.text, ?3) > 0)
		FROM channels c
		JOIN servers v ON v.id = c.server
		LEFT JOIN reads r ON r.server = c.server AND r.channel = c.id
		LEFT JOIN messages m ON m.server = c.server AND m.channel = c.id
			AND m.arrival > coalesce(r.arrival, 0) AND m.sent_at >= v.joined_at AND m.author <> ?2
			AND NOT EXISTS (SELECT 1 FROM revisions x WHERE x.server = m.server AND x.message = m.id
				AND x.author = m.author AND x.text IS NULL)
		WHERE c.server = ?1 AND `+known+`
		GROUP BY c.id ORDER BY c.created, c.id`, server, s.Me(), MentionOf(s.Me()))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Channel
	for rows.Next() {
		var c Channel
		if err := rows.Scan(&c.ID, &c.Name, &c.Kind, &c.Unread, &c.Mentions); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	return out, s.arrange(server, out)
}

func (s *Store) MarkRead(server, channel string) error {
	_, err := s.db.Exec(`INSERT INTO reads (server, channel, arrival)
		SELECT ?1, ?2, coalesce(max(arrival), 0) FROM messages WHERE server = ?1 AND channel = ?2
		ON CONFLICT DO UPDATE SET arrival = excluded.arrival`, server, channel)
	return err
}

// maxAhead is how far someone's clock may be ahead of ours. Messages are shown in
// order of time, so one from next year would stay at the bottom for a year.
const maxAhead = 24 * time.Hour

var errEarly = errors.New("that comes from the future. Check this computer's clock")

// Append signs e as our own newest entry and applies it.
func (s *Store) Append(server string, e Entry) (signed Signed, err error) {
	err = s.tx(func(tx *sql.Tx) error {
		signed, err = s.append(tx, server, e)
		return err
	})
	return signed, err
}

func (s *Store) append(tx *sql.Tx, server string, e Entry) (Signed, error) {
	e.Device, e.Author, e.SentAt = s.id.Key(), s.Me(), time.Now().UnixMilli()
	// Our own entries are ordered by time, so no two may share one, and a
	// clock that was set back must not put new entries before old ones. They also come
	// after everything that counts of the devices we removed, and a key after the last one.
	var last int64
	err := tx.QueryRow(`SELECT max(coalesce((SELECT max(at) FROM entries WHERE server = ?1 AND person = ?2 AND at < ?3), 0),
		coalesce((SELECT max(until) FROM devices WHERE server = ?1 AND person = ?2 AND until < ?3), 0),
		coalesce((SELECT key_at FROM servers WHERE id = ?1 AND ?4), 0))`,
		server, e.Author, e.SentAt+maxAhead.Milliseconds(), e.Kind == KindKey).Scan(&last)
	if err != nil {
		return Signed{}, err
	}
	e.SentAt = max(e.SentAt, last+1)
	if e.Kind == KindKey {
		if e.Key, err = s.newKey(tx, server, e); err != nil {
			return Signed{}, err
		}
	}
	if err := e.validate(); err != nil {
		return Signed{}, err
	}
	signed, err := sign(s.id, server, e)
	if err != nil {
		return Signed{}, err
	}
	e.ID = signed.ID(server)
	// Notes stay here if this is our only device, so nobody has to get them.
	unsent := waiting
	var alone bool
	if err := tx.QueryRow(`SELECT peer = ? AND node = '' FROM servers WHERE id = ?`, e.Author, server).Scan(&alone); err == nil && alone {
		unsent = 0
	}
	if _, err := tx.Exec(`INSERT INTO entries (server, id, author, person, at, body, sig, content, unsent) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		server, e.ID, e.Device, e.Author, e.SentAt, signed.Body, signed.Sig, signed.Content, unsent); err != nil {
		return Signed{}, err
	}
	return signed, s.apply(tx, server, e)
}

// Receive verifies and applies an entry from another member, or another device of ours. The
// entry is returned with fresh = false if we already had it, or if it doesn't count.
func (s *Store) Receive(server string, signed Signed) (e Entry, fresh bool, err error) {
	if e, err = open(server, signed); err != nil {
		return e, false, err
	}
	if e.SentAt > time.Now().Add(maxAhead).UnixMilli() {
		return e, false, errEarly
	}
	err = s.tx(func(tx *sql.Tx) error {
		var known bool
		if err := tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM entries WHERE server = ? AND id = ?)`, server, e.ID).Scan(&known); err != nil || known {
			return err
		}
		if e.Devices != nil { // first, as it can say whose this is, and whether it counts
			if v, err := s.servers(tx, `WHERE id = ?`, server); err != nil || len(v) == 0 || v[0].Removed {
				return err
			}
			if err := s.learn(tx, server, *e.Devices); err != nil {
				return err
			}
		}
		if e.Author, err = s.whose(tx, server, e.Device, e.SentAt, signed.Body); err != nil {
			return err
		}
		if fresh = e.Author != ""; !fresh {
			// In a chat we may only hear later that it's from a device of theirs.
			var stranger bool
			if err := tx.QueryRow(`SELECT peer <> '' AND NOT EXISTS (SELECT 1 FROM devices WHERE server = ?1 AND key = ?2)
				FROM servers WHERE id = ?1`, server, e.Device).Scan(&stranger); err != nil || !stranger {
				return err
			}
		}
		if _, err := tx.Exec(`INSERT INTO entries (server, id, author, person, at, body, sig, content) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			server, e.ID, e.Device, e.Author, e.SentAt, signed.Body, signed.Sig, signed.Content); err != nil || !fresh {
			return err
		}
		if err := s.apply(tx, server, e); err != nil || !e.Gone {
			return err
		}
		return missed(tx, server, e)
	})
	return e, fresh, err
}

// apply updates the derived tables. Entries can arrive in any order, so every
// statement has to give the same result no matter when it runs.
func (s *Store) apply(tx *sql.Tx, server string, e Entry) error {
	if e.Gone && e.Kind != KindText {
		return nil // something else counts
	}
	var err error
	switch e.Kind {
	case KindText:
		if _, err = tx.Exec(`INSERT INTO messages (server, id, channel, author, sent_at, text, reply) VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7)
			ON CONFLICT DO UPDATE SET text = ?6 WHERE text = ''`,
			server, e.ID, e.Channel, e.Author, e.SentAt, e.Text, e.Target); err != nil {
			return err
		}
		if e.Author == s.Me() { // whoever writes has read what came before, if only on another device
			if _, err = tx.Exec(`INSERT INTO reads (server, channel, arrival) SELECT server, channel, arrival FROM messages WHERE server = ? AND id = ?
				ON CONFLICT DO UPDATE SET arrival = max(arrival, excluded.arrival)`, server, e.ID); err != nil {
				return err
			}
		}
		err = meet(tx, server, e)
	case KindEdit, KindDelete:
		text := sql.NullString{String: e.Text, Valid: e.Kind == KindEdit}
		_, err = tx.Exec(`INSERT INTO revisions (server, message, author, ord, text) VALUES (?1, ?2, ?3, ?4, ?5)
			ON CONFLICT DO UPDATE SET ord = ?4, text = ?5 WHERE ord < ?4`, server, e.Target, e.Author, e.order(), text)
	case KindReact:
		_, err = tx.Exec(`INSERT INTO reactions (server, message, author, emote, ord, active) VALUES (?1, ?2, ?3, ?4, ?5, ?6)
			ON CONFLICT DO UPDATE SET ord = ?5, active = ?6 WHERE ord < ?5`,
			server, e.Target, e.Author, e.Emote, e.order(), !e.Off)
	case KindChannel:
		if _, err = tx.Exec(`INSERT INTO channels (server, id, ord, name, kind, created, deleted)
			SELECT ?1, ?2, ?3, ?4, ?5, ?6, ?7 FROM servers WHERE id = ?1 AND owner = ?8
			ON CONFLICT DO UPDATE SET ord = ?3, name = ?4, kind = ?5, deleted = ?7 WHERE ord < ?3`,
			server, e.Channel, e.order(), e.Name, e.Type, e.SentAt, e.Off, e.Author); err != nil {
			return err
		}
		// Channels are listed by age, and the oldest entry may arrive last.
		_, err = tx.Exec(`UPDATE channels SET created = ?3 WHERE server = ?1 AND id = ?2 AND created > ?3
			AND EXISTS (SELECT 1 FROM servers WHERE id = ?1 AND owner = ?4)`, server, e.Channel, e.SentAt, e.Author)
	case KindServer:
		_, err = tx.Exec(`UPDATE servers SET name = ?3, name_ord = ?4 WHERE id = ?1 AND owner = ?2 AND name_ord < ?4`,
			server, e.Author, e.Name, e.order())
	case KindNode:
		err = s.move(tx, server, e)
	case KindKey:
		var counts bool
		if counts, err = s.rekey(tx, server, e); counts && err == nil {
			err = s.settle(tx, server)
		}
	case KindPart:
		err = s.applyPart(tx, server, e)
	case KindProfile:
		key, value := e.Author, ""
		var data, file []byte
		switch e.Type {
		case PartDevice:
			key, value, data = e.Device, deviceID(e), e.Seal
		case PartAbout:
			value = e.Text
		case PartPicture, PartBackground:
			var moving *File
			if len(e.Files) > 0 {
				moving = &e.Files[0]
				if file, err = json.Marshal(moving); err != nil {
					return err
				}
			}
			value, data = pictureID(e.Data, moving), e.Data
		default:
			return meet(tx, server, e) // a part of a later version, which stays in the log
		}
		if _, err = tx.Exec(`INSERT INTO profiles (server, key, part, ord, value, data, file) VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7)
			ON CONFLICT DO UPDATE SET ord = ?4, value = ?5, data = ?6, file = ?7 WHERE ord < ?4`,
			server, key, e.Type, e.order(), value, data, file); err != nil {
			return err
		}
		if key == s.Me() && e.Device != s.id.Key() && e.Type != PartDevice { // this device shows the same from now on
			if _, err := tx.Exec(`INSERT INTO own_profile (part, value, data, file)
				SELECT part, value, data, file FROM profiles WHERE key = ? AND part = ? ORDER BY ord DESC LIMIT 1
				ON CONFLICT DO UPDATE SET value = excluded.value, data = excluded.data, file = excluded.file`, key, e.Type); err != nil {
				return err
			}
		}
		err = meet(tx, server, e)
	}
	return err
}

// replay applies entries again.
func (s *Store) replay(tx *sql.Tx, which string, args ...any) error {
	return each(tx, which, args, func(server string, e Entry) error { return s.apply(tx, server, e) })
}

// isKey finds entries with a new key, in SQL.
const isKey = `instr(body, CAST('"kind":"key"' AS BLOB))`

// each calls f with those entries that count, the newest first, as they replace the others.
func each(tx *sql.Tx, which string, args []any, f func(server string, e Entry) error) error {
	rows, err := tx.Query(`SELECT server, id, person, body, content FROM entries WHERE person <> '' AND (`+which+`) ORDER BY at DESC`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	var servers []string
	var entries []Entry
	for rows.Next() {
		var server, id, person string
		var signed Signed
		if err := rows.Scan(&server, &id, &person, &signed.Body, &signed.Content); err != nil {
			return err
		}
		if e, err := parse(signed); err == nil && e.validate() == nil {
			e.ID, e.Author = id, person
			servers, entries = append(servers, server), append(entries, e)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	for i, e := range entries {
		if err := f(servers[i], e); err != nil {
			return err
		}
	}
	return nil
}

// meet adds the author of an entry to the members. Presence is the better source
// for names; this covers people we have only ever met through synced history.
func meet(tx *sql.Tx, server string, e Entry) error {
	name, err := CleanName(e.Name)
	if err != nil {
		return nil
	}
	_, err = tx.Exec(`INSERT INTO members (server, key, name) VALUES (?1, ?2, ?3)
		ON CONFLICT DO UPDATE SET name = ?3 WHERE name = ''`, server, e.Author, name)
	return err
}

// To find out what they are missing, two members compare digests: one hash for
// every bucket of entry ids. Only buckets that differ need a closer look.
const (
	buckets    = 256
	digestPart = 16
	DigestSize = buckets * digestPart
)

// bucket spreads ids evenly, since they are hashes themselves.
func bucket(id string) byte {
	b, _ := base64.RawURLEncoding.DecodeString(id[:2] + "AA")
	return b[0]
}

// ids calls f with the id of every entry, in a fixed order.
func (s *Store) ids(server string, f func(id string)) error {
	rows, err := s.db.Query(`SELECT id FROM entries WHERE server = ? AND person <> '' ORDER BY id`, server)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		f(id)
	}
	return rows.Err()
}

func (s *Store) Digest(server string) ([]byte, error) {
	var hashes [buckets]hash.Hash
	for i := range hashes {
		hashes[i] = sha256.New()
	}
	if err := s.ids(server, func(id string) { hashes[bucket(id)].Write([]byte(id)) }); err != nil {
		return nil, err
	}
	out := make([]byte, 0, DigestSize)
	for _, h := range hashes {
		out = append(out, h.Sum(nil)[:digestPart]...)
	}
	return out, nil
}

// Differing returns the buckets in which two digests differ.
func Differing(a, b []byte) []byte {
	var out []byte
	for i := range buckets {
		if part := i * digestPart; !bytes.Equal(a[part:part+digestPart], b[part:part+digestPart]) {
			out = append(out, byte(i))
		}
	}
	return out
}

// IDs lists the entries in the given buckets.
func (s *Store) IDs(server string, in []byte) (map[byte][]string, error) {
	out := map[byte][]string{}
	err := s.ids(server, func(id string) {
		if b := bucket(id); bytes.IndexByte(in, b) >= 0 {
			out[b] = append(out[b], id)
		}
	})
	return out, err
}

// Lacking returns those of the given ids that we have no entry for.
func (s *Store) Lacking(server string, ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil // json_each would read the null that nil becomes as one id
	}
	list, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`SELECT value FROM json_each(?)
		WHERE NOT EXISTS (SELECT 1 FROM entries WHERE server = ? AND id = value)`, string(list), server)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// Entries returns the entries with the given ids, as many as fit in maxBytes but
// at least one.
func (s *Store) Entries(server string, ids []string, maxBytes int) ([]Signed, error) {
	list, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	return s.signed(maxBytes, `SELECT body, sig, content FROM entries WHERE server = ? AND id IN (SELECT value FROM json_each(?))`, server, string(list))
}

func (s *Store) signed(maxBytes int, query string, args ...any) (out []Signed, err error) {
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	size := 0
	for rows.Next() {
		var v Signed
		if err := rows.Scan(&v.Body, &v.Sig, &v.Content); err != nil {
			return nil, err
		}
		if size += v.Size(); size > maxBytes && len(out) > 0 {
			break
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

type Quote struct{ ID, Key, Name, Text string }

type Reaction struct {
	Emote string
	Keys  []string
}

type Message struct {
	ID, Channel, Key, Name, Text string
	SentAt                       int64
	Edited, Pending              bool
	Reply                        *Quote
	Reactions                    []Reaction
	Files                        []File
}

// Files are read from the entry itself.
const selectMessages = `
	SELECT m.id, m.channel, m.author, coalesce(p.name, ''), coalesce(r.text, m.text), m.sent_at, r.ord IS NOT NULL,
		coalesce(me.unsent, 0) = 1,
		m.reply, coalesce(q.author, ''), coalesce(qp.name, ''),
		CASE WHEN qr.ord IS NOT NULL THEN coalesce(qr.text, '') ELSE coalesce(q.text, '') END,
		CASE WHEN qr.ord IS NULL OR qr.text IS NOT NULL THEN coalesce(qe.content, qe.body) END,
		coalesce(me.content, me.body)
	FROM messages m
	LEFT JOIN entries me ON me.server = m.server AND me.id = m.id
	LEFT JOIN members p ON p.server = m.server AND p.key = m.author
	LEFT JOIN revisions r ON r.server = m.server AND r.message = m.id AND r.author = m.author
	LEFT JOIN messages q ON q.server = m.server AND q.id = m.reply
	LEFT JOIN entries qe ON qe.server = q.server AND qe.id = q.id
	LEFT JOIN members qp ON qp.server = q.server AND qp.key = q.author
	LEFT JOIN revisions qr ON qr.server = q.server AND qr.message = q.id AND qr.author = q.author
	WHERE m.server = ?1 AND (r.ord IS NULL OR r.text IS NOT NULL) `

// Messages returns a page ending just before the given message, oldest first.
func (s *Store) Messages(server, channel, before string, limit int) ([]Message, error) {
	out, err := s.query(selectMessages+`AND m.channel = ?2 AND (?3 = '' OR (m.sent_at, m.id) <
			(SELECT sent_at, id FROM messages WHERE server = ?1 AND id = ?3))
		ORDER BY m.sent_at DESC, m.id DESC LIMIT ?4`, server, channel, before, limit)
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, err
}

// Search returns matching messages, newest first.
func (s *Store) Search(server, text string, limit int) ([]Message, error) {
	pattern := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(text) + "%"
	return s.query(selectMessages+`AND coalesce(r.text, m.text) LIKE ?2 ESCAPE '\'
			AND EXISTS (SELECT 1 FROM channels c WHERE c.server = m.server AND c.id = m.channel AND `+known+`)
		ORDER BY m.sent_at DESC, m.id DESC LIMIT ?3`, server, pattern, limit)
}

func (s *Store) query(query string, args ...any) ([]Message, error) {
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Message{}
	for rows.Next() {
		var m Message
		var q Quote
		var body, quoted []byte
		if err := rows.Scan(&m.ID, &m.Channel, &m.Key, &m.Name, &m.Text, &m.SentAt, &m.Edited, &m.Pending,
			&q.ID, &q.Key, &q.Name, &q.Text, &quoted, &body); err != nil {
			return nil, err
		}
		m.Files = filesOf(body)
		if q.ID != "" {
			// A message that has nothing but files is quoted as the name of the first.
			if files := filesOf(quoted); q.Text == "" && len(files) > 0 {
				q.Text = files[0].Name
			}
			m.Reply = &q
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	return out, s.addReactions(args[0].(string), out)
}

func (s *Store) addReactions(server string, messages []Message) error {
	if len(messages) == 0 {
		return nil // json_each would read the null that nil becomes as one id
	}
	at := make(map[string]int, len(messages))
	ids := make([]string, len(messages))
	for i, m := range messages {
		at[m.ID], ids[i] = i, m.ID
	}
	list, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	rows, err := s.db.Query(`SELECT message, emote, author FROM reactions
		WHERE server = ? AND message IN (SELECT value FROM json_each(?)) AND active ORDER BY ord, author`, server, string(list))
	if err != nil {
		return err
	}
	defer rows.Close()
	index := map[[2]string]int{} // of each emote in the reactions of a message
	for rows.Next() {
		var message, emote, author string
		if err := rows.Scan(&message, &emote, &author); err != nil {
			return err
		}
		m := &messages[at[message]]
		n, ok := index[[2]string{message, emote}]
		if !ok {
			n = len(m.Reactions)
			index[[2]string{message, emote}] = n
			m.Reactions = append(m.Reactions, Reaction{Emote: emote})
		}
		m.Reactions[n].Keys = append(m.Reactions[n].Keys, author)
	}
	return rows.Err()
}

// ChannelOf returns the channel and author of a message.
func (s *Store) ChannelOf(server, message string) (channel, author string, err error) {
	err = s.db.QueryRow(`SELECT channel, author FROM messages WHERE server = ? AND id = ?`, server, message).Scan(&channel, &author)
	if errors.Is(err, sql.ErrNoRows) {
		err = errors.New("that message is gone")
	}
	return channel, author, err
}
