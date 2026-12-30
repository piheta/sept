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
	rows, err := s.db.Query(`SELECT p.part, p.value FROM servers v JOIN now p ON p.server = v.id
		WHERE v.peer = ? AND (p.part = 'name' OR p.part GLOB 'server/*' OR p.part GLOB 'device/*') ORDER BY p.at, p.id`, s.Me())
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
	_, err := s.db.Exec(`UPDATE servers AS s SET joined_at = max(p.at, v.joined_at) FROM servers v JOIN now p ON p.server = v.id
		WHERE v.peer = ? AND p.part = 'server/' || s.id AND s.id = ?`, s.Me(), server)
	return err
}

// Removed tells whether another device of ours removed this one.
func (s *Store) Removed() (bool, error) {
	list, err := s.Own()
	on, _ := list.Devices()
	return !slices.Contains(on, s.id.Key()), err
}

// LastOf returns when a device of ours wrote its newest entry, or 0. If another one has listed what stays of it
// already, it's after that. Such a list says nothing, as nobody had removed the device yet.
func (s *Store) LastOf(device string) (at int64, err error) {
	err = s.db.QueryRow(`SELECT coalesce(max(at), 0) FROM (SELECT at FROM entries WHERE author = ?1
			UNION ALL SELECT at + 1 FROM kept WHERE id = '`+keepDevice+`' || ?1 AND who = ?2) WHERE at < ?3`,
		device, s.Me(), time.Now().Add(maxAhead).UnixMilli()).Scan(&at)
	return at, err
}
