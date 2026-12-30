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
// they may do that. So before the owner changes roles, their app lists what others did with theirs
// until then, see keep.go.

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

const MaxRoles = 50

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

// weigh works out what counts of those parts that take a right: what someone said who has it now,
// and what the owner's app listed. which tells in SQL what to look at. Its arguments start at ?3.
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
	_, err = tx.Exec(`UPDATE parts AS p SET counts = NOT counts WHERE server = ?1 AND needs <> '' AND `+which+`
		AND counts <> (person || ' ' || needs IN (SELECT value FROM json_each(?2)) OR part NOT GLOB '`+partKeep+`*' AND `+stays(`s.part = 'keep/roles'`)+`)`,
		append([]any{server, asJSON(can)}, args...)...)
	return err
}

// dismiss takes the roles of the people whom we removed, or what they write now with an old date would count. That
// comes with a list of what everyone did with theirs, so it waits until we have it all, see Keep.
func (s *Store) dismiss(tx *sql.Tx, server string) error {
	roles, err := rolesOf(tx, server)
	var out []string
	err2 := find(tx, &out, `SELECT json_group_array(m.key) FROM members m JOIN servers v ON v.id = m.server
		WHERE v.id = ? AND v.owner = ? AND m.until IS NOT NULL`, server, s.Me())
	had := len(roles.Has)
	maps.DeleteFunc(roles.Has, func(person string, _ []string) bool { return slices.Contains(out, person) })
	if err = errors.Join(err, err2); err == nil && len(roles.Has) < had {
		_, err = s.append(tx, server, Entry{Kind: KindPart, Type: PartRoles, Roles: &roles})
	}
	return err
}

// Deleted lists the messages with files that were deleted.
func (s *Store) Deleted(server string) (ids []string, err error) {
	err = find(s.db, &ids, `SELECT json_group_array(DISTINCT e.id) FROM parts d JOIN entries e ON e.server = d.server AND e.id = substr(d.part, 8)
		WHERE d.server = ? AND d.counts = 1 AND d.part GLOB 'delete/*' AND instr(`+said+`, CAST('"files":' AS BLOB))`, server)
	return ids, err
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
