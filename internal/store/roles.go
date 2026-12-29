package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/piheta/sept/internal/identity"
)

// Roles let people do more in a server than write. What someone changes for everyone counts while
// they may do that: it can't go by the date, as they choose it. So before the owner changes roles,
// their app names what others did with theirs until then, see keep. Who could write in a channel
// does go by the date of the message, or old ones would vanish.

// Roles are all of a server, and who has which. Each change by the owner has all of it, and the
// newest counts. The first role that someone has in the list gives their name its colour.
type Roles struct {
	List []Role `json:"list"`
	// Has is the ids of the roles that a person has.
	Has map[string][]string `json:"has,omitempty"`
}

type Role struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Colour string   `json:"colour,omitempty"`
	Can    []string `json:"can,omitempty"` // later versions may know more
}

// What a role can let people do, and what none can.
const (
	CanPage     = "page"     // change the server's page
	CanChannels = "channels" // add and change channels
	CanDelete   = "delete"   // delete what others wrote
	onlyOwner   = "owner"
)

const (
	MaxRoles = 50
	maxKeep  = 4500 // as many as an entry has room for
)

// Admin is there in every server until its owner changes something about roles.
var Admin = Role{ID: "admin", Name: "Admin", Colour: "amber", Can: []string{CanPage, CanChannels, CanDelete}}

func (r *Roles) validate() error {
	if r == nil {
		return errors.New("no roles")
	}
	if len(r.List) > MaxRoles {
		return fmt.Errorf("a server can have %d roles at most", MaxRoles)
	}
	for i, role := range r.List {
		if slices.ContainsFunc(r.List[:i], func(v Role) bool { return v.ID == role.ID }) {
			return errors.New("that role is there twice")
		}
		if len(role.Colour) > 64 {
			return errors.New("bad colour")
		}
		if err := errors.Join(validIDs([]string{role.ID}, 1), validIDs(role.Can, MaxRoles), validName(role.Name)); err != nil {
			return err
		}
	}
	for person, ids := range r.Has {
		if !identity.ValidKey(person) {
			return errors.New("bad person")
		}
		if err := validIDs(ids, MaxRoles); err != nil {
			return err
		}
	}
	return nil
}

// Can lists what someone's roles let them do.
func (r Roles) Can(person string) (out []string) {
	for _, role := range r.List {
		if slices.Contains(r.Has[person], role.ID) {
			out = append(out, role.Can...)
		}
	}
	return out
}

func (s *Store) Roles(server string) (Roles, error) { return rolesOf(s.db, server) }

func rolesOf(db querier, server string) (Roles, error) {
	r := Roles{Has: map[string][]string{}}
	var value []byte
	err := db.QueryRow(`SELECT value FROM now WHERE server = ? AND part = ?`, server, PartRoles).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		r.List = []Role{Admin}
		return r, nil
	} else if err == nil {
		err = json.Unmarshal(value, &r)
	}
	return r, err
}

// kept are the entries that the owner's app named, in SQL.
const kept = `SELECT e.value FROM parts k, json_each(k.value) e WHERE k.server = ?1 AND k.counts = 1 AND k.part = '` + PartKeep + `'`

// weigh works out what counts of those parts that take a right: what someone said who has it now,
// and what the owner's app named. which tells in SQL what to look at. Its arguments start at ?3.
func weigh(tx *sql.Tx, server, which string, args ...any) error {
	roles, err := rolesOf(tx, server)
	if err != nil {
		return err
	}
	can := []string{}
	for person := range roles.Has {
		for _, what := range roles.Can(person) {
			can = append(can, person+" "+what)
		}
	}
	_, err = tx.Exec(`UPDATE parts SET counts = NOT counts WHERE server = ?1 AND needs <> '' AND `+which+`
		AND counts <> (person || ' ' || needs IN (SELECT value FROM json_each(?2)) OR id IN (`+kept+`))`,
		append([]any{server, asJSON(can)}, args...)...)
	return err
}

// dismiss takes the roles of people who are removed, or what they write now with an old date would count.
func (s *Store) dismiss(tx *sql.Tx, server string, people map[string]int64) error {
	roles, err := rolesOf(tx, server)
	had := len(roles.Has)
	maps.DeleteFunc(roles.Has, func(person string, _ []string) bool { _, out := people[person]; return out })
	if err == nil && len(roles.Has) < had {
		_, err = s.append(tx, server, Entry{Kind: KindPart, Type: PartRoles, Roles: &roles})
	}
	return err
}

// keep names what others did with their roles until now, so that it goes on to count when they lose
// them.
func (s *Store) keep(tx *sql.Tx, server string) error {
	var list []byte
	var ids []string
	err := tx.QueryRow(`SELECT json_group_array(id) FROM parts WHERE server = ?1 AND needs <> '' AND counts = 1 AND id NOT IN (`+kept+`)`,
		server).Scan(&list)
	if err == nil {
		err = json.Unmarshal(list, &ids)
	}
	for some := range slices.Chunk(ids, maxKeep) {
		if err == nil {
			_, err = s.append(tx, server, Entry{Kind: KindPart, Type: PartKeep, Keep: some})
		}
	}
	return err
}

// Deleted lists the messages with files that were deleted.
func (s *Store) Deleted(server string) (ids []string, err error) {
	var list []byte
	if err := s.db.QueryRow(`SELECT json_group_array(DISTINCT e.id) FROM parts d JOIN entries e ON e.server = d.server AND e.id = substr(d.part, 8)
		WHERE d.server = ? AND d.counts = 1 AND d.part GLOB 'delete/*' AND instr(`+said+`, CAST('"files":' AS BLOB))`, server).Scan(&list); err != nil {
		return nil, err
	}
	return ids, json.Unmarshal(list, &ids)
}

// counts tells whether a message is shown, or whether what an entry says about the server counts.
func counts(tx *sql.Tx, server string, e Entry) (yes bool, err error) {
	part, _, _ := e.part()
	switch {
	case e.Kind == KindText:
		err = tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM shown WHERE server = ? AND id = ?)`, server, e.ID).Scan(&yes)
	case part != "":
		err = tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM parts WHERE server = ? AND counts = 1 AND part = ? AND at = ? AND id = ?)`,
			server, part, e.SentAt, e.ID).Scan(&yes)
	default:
		yes = true
	}
	return yes, err
}
