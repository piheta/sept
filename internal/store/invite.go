package store

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/piheta/sept/internal/identity"
	"github.com/piheta/sept/internal/invite"
)

// Invite returns what it takes to get into a server, or to find it again.
func (s *Store) Invite(server string) (invite.Invite, error) {
	v, err := s.Server(server) // for the current name
	if err != nil {
		return invite.Invite{}, err
	}
	inv := invite.Invite{Name: v.Name, Node: v.Node, Owner: v.Owner, Secret: v.Secret, Peer: v.Peer}
	makers := []string{v.Key.Maker(v.Owner)}
	if v.Key.N > 0 {
		inv.Key = &v.Key
	}
	var move Signed
	var by string
	err = s.db.QueryRow(`SELECT e.body, e.sig, e.content, e.author FROM servers v JOIN entries e ON e.server = v.id AND e.id = substr(v.node_ord, 18)
		WHERE v.id = ?`, server).Scan(&move.Body, &move.Sig, &move.Content, &by)
	if err == nil {
		makers = append(makers, by)
		inv.Move, err = json.Marshal(move)
	} else if errors.Is(err, sql.ErrNoRows) {
		err = nil // it's still where it was created
	}
	person, err2 := s.whose(s.db, server, makers[0], v.Key.At, nil, nil)
	list, err3 := listOf(s.db, server, person)
	if list = list.Shown(makers...); len(list.Links) > 0 {
		inv.List = &list
	}
	return inv, errors.Join(err, err2, err3)
}

// NamesItsNode tells whether an invite leads to the node that it names, which is the one that people see
// before they join. Take goes by the owner's entry about a move. In every invite that we make, the two
// are the same, as move sets both.
func NamesItsNode(inv invite.Invite) bool {
	if len(inv.Move) == 0 {
		return true
	}
	var move Signed
	if json.Unmarshal(inv.Move, &move) != nil {
		return false
	}
	e, err := parse(move)
	return err == nil && e.node() == inv.Node
}

// Take puts us in the server or the chat of an invite, or brings what we don't know about one
// that we are in: its key, and where it moved to. It tells which it is, and whether there was
// anything. A chat that someone asks us for is a request.
func (s *Store) Take(inv invite.Invite, request bool) (id string, news bool, err error) {
	v := Server{ID: inv.Server(s.Me()), Name: inv.Name, Node: inv.Node, Owner: inv.Owner, Secret: inv.Secret, Peer: inv.Peer, Request: request}
	if inv.Key != nil {
		if v.Key = *inv.Key; !v.Key.Valid(v.ID, v.Owner) {
			return "", false, invite.ErrInvalid
		} else if v.Key.At > time.Now().Add(maxAhead).UnixMilli() {
			return "", false, errEarly
		}
	}
	var move Signed
	if len(inv.Move) > 0 && json.Unmarshal(inv.Move, &move) != nil {
		return "", false, invite.ErrInvalid
	}
	if err := s.tx(func(tx *sql.Tx) error {
		again, err := s.unheard(tx, v)
		if err != nil {
			return err
		}
		if news, err = s.take(tx, v, inv.List); err != nil {
			return err
		}
		for _, e := range again {
			if _, err := s.append(tx, v.ID, e); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return "", false, err
	}
	// If the owner didn't sign this, the server is where the invite says.
	_, moved, _ := s.Receive(v.ID, move)
	return v.ID, news || moved, nil
}

// take does that for a server with its key, and with the list that shows whose device made it.
func (s *Store) take(tx *sql.Tx, v Server, list *identity.List) (news bool, err error) {
	found, err := s.servers(tx, `WHERE id = ?`, v.ID)
	if err != nil {
		return false, err
	}
	if news = len(found) == 0; news {
		if err := s.addServer(tx, v); err != nil {
			return false, err
		}
	}
	if list != nil && v.Peer != "" {
		if early, err := s.learn(tx, v.ID, *list); err != nil || len(early) > 0 {
			return false, cmp.Or(err, errEarly)
		}
	} else if list != nil { // someone chose to trust this, so it comes before what we heard
		before, err := listOf(tx, v.ID, v.Owner)
		if err != nil {
			return false, err
		}
		if _, _, err := takeIn(tx, v.ID, identity.List{Person: v.Owner, Links: list.Links}); err != nil {
			return false, err
		}
		if err := setList(tx, v.ID, identity.Settle(v.Owner, nil, slices.Concat(list.Links, before.Links))); err != nil {
			return false, err
		}
	}
	if !news {
		if news, err = s.adopt(tx, found[0], v.Key); err != nil {
			return false, err
		}
	}
	if v.Key.N > 0 { // nobody else can make one
		by, err := s.whose(tx, v.ID, v.Key.Maker(v.Owner), v.Key.At, nil, nil)
		if err != nil || by == "" || v.Peer == "" && by != v.Owner {
			return false, cmp.Or(err, invite.ErrInvalid)
		}
	}
	if v.Peer != "" && !news {
		return false, nil // anyone can knock as often as they like
	}
	return news, s.settle(tx, v.ID)
}

// adopt takes the key that an invite has for a server we are in, and tells whether that is news.
func (s *Store) adopt(tx *sql.Tx, old Server, key invite.Key) (bool, error) {
	newer, err := follows(tx, old, key)
	if err != nil || !newer && !(key.Same(old.Key) && old.Out()) {
		return false, err
	}
	if old.Removed {
		if !newer {
			return false, ErrRemoved
		}
		// They may have let us in again. If not, the entry with this key says so. This is
		// like joining: what others wrote until now doesn't count as unread.
		if _, err := tx.Exec(`UPDATE members SET until = NULL WHERE server = ? AND key = ?`, old.ID, s.Me()); err != nil {
			return false, err
		}
		if _, err := tx.Exec(`UPDATE servers SET joined_at = ? WHERE id = ?`, time.Now().UnixMilli(), old.ID); err != nil {
			return false, err
		}
	}
	return true, s.useKey(tx, old, key, Entry{SentAt: key.At})
}
