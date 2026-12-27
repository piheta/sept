package store

import (
	"slices"
	"time"
)

// Our devices keep in step through our notes. Once we have several, those are on a node like any
// other chat, and only our devices are in it. What one tells the others there is an entry of kind
// "part", as an owner has for a server. The newest of each type counts:
//
//	server/<id>   an invite to a server or chat that we are in, or "left" or "declined"
//	device/<key>  what a device is called
//	name          what we are
//
// What we show in our profile needs nothing of its own, see apply.

// Said returns what our devices told each other, and its types in the order in which that
// happened.
func (s *Store) Said() (types []string, said map[string]string, err error) {
	rows, err := s.db.Query(`SELECT p.part, p.value FROM servers v JOIN server_parts p ON p.server = v.id
		WHERE v.peer = ? ORDER BY p.ord`, s.Me())
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	said = map[string]string{}
	for rows.Next() {
		var name, value string
		if err := rows.Scan(&name, &value); err != nil {
			return nil, nil, err
		}
		types, said[name] = append(types, name), value
	}
	return types, said, rows.Err()
}

// MarkJoined has a server that another device of ours told us about count as joined since then,
// or since we have our notes, if that was later. What others wrote after that is unread.
func (s *Store) MarkJoined(server string) error {
	_, err := s.db.Exec(`UPDATE servers AS s SET joined_at = max(e.at, v.joined_at) FROM servers v JOIN server_parts p ON p.server = v.id
		JOIN entries e ON e.server = v.id AND e.id = substr(p.ord, 18)
		WHERE v.peer = ? AND p.part = 'server/' || s.id AND s.id = ?`, s.Me(), server)
	return err
}

// Removed tells whether another device of ours removed this one.
func (s *Store) Removed() (bool, error) {
	list, err := s.Own()
	on, _ := list.Devices()
	return !slices.Contains(on, s.id.Key()), err
}

// LastOf returns when a device of ours wrote its newest entry, or 0.
func (s *Store) LastOf(device string) (at int64, err error) {
	err = s.db.QueryRow(`SELECT coalesce(max(at), 0) FROM entries WHERE author = ? AND at < ?`,
		device, time.Now().Add(maxAhead).UnixMilli()).Scan(&at)
	return at, err
}
