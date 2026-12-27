package store

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
)

// What the owner sets about a server besides its name and node. Each part is an
// entry of its own, and the newest one counts.
const (
	PartIcon  = "icon"  // a picture, like a profile picture
	PartOrder = "order" // the order of the channels
)

// MaxChannels is how many channels an order can list.
const MaxChannels = 500

func validPart(e Entry) error {
	switch e.Type {
	case PartIcon:
		if err := validPicture(e.Data); err != nil {
			return err
		}
		return validMoving(e.Data, e.Files)
	case PartOrder:
		if len(e.Order) > MaxChannels {
			return errors.New("too many channels")
		}
		for _, id := range e.Order {
			if id == "" || len(id) > 64 {
				return errors.New("bad channel")
			}
		}
	}
	return nil // later versions may know other parts
}

// applyPart keeps the newest part that the owner wrote, or in our notes one of our devices.
func (s *Store) applyPart(tx *sql.Tx, server string, e Entry) error {
	var value string
	var data, file []byte
	var err error
	by := "owner"
	switch e.Type {
	case PartIcon:
		var moving *File
		if len(e.Files) > 0 {
			moving = &e.Files[0]
			if file, err = json.Marshal(moving); err != nil {
				return err
			}
		}
		value, data = pictureID(e.Data, moving), e.Data
	case PartOrder:
		order, err := json.Marshal(e.Order)
		if err != nil {
			return err
		}
		value = string(order)
	default:
		if value, by = e.Text, "peer"; e.Author != s.Me() {
			return nil
		}
	}
	_, err = tx.Exec(`INSERT INTO server_parts (server, part, ord, value, data, file)
		SELECT ?1, ?2, ?3, ?4, ?5, ?6 FROM servers WHERE id = ?1 AND `+by+` = ?7
		ON CONFLICT DO UPDATE SET ord = ?3, value = ?4, data = ?5, file = ?6 WHERE ord < ?3`,
		server, e.Type, e.order(), value, data, file, e.Author)
	return err
}

// Icons has the id of the icon of every server that has one.
func (s *Store) Icons() (map[string]string, error) {
	rows, err := s.db.Query(`SELECT server, value FROM server_parts WHERE part = ? AND value <> ''`, PartIcon)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var server, id string
		if err := rows.Scan(&server, &id); err != nil {
			return nil, err
		}
		out[server] = id
	}
	return out, rows.Err()
}

// arrange puts channels in the order the owner chose. Those it doesn't list,
// such as ones made since, come after the others and keep their order.
func (s *Store) arrange(server string, channels []Channel) error {
	var value string
	err := s.db.QueryRow(`SELECT value FROM server_parts WHERE server = ? AND part = ?`, server, PartOrder).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	var order []string
	if err == nil {
		err = json.Unmarshal([]byte(value), &order)
	}
	if err != nil {
		return err
	}
	place := make(map[string]int, len(order))
	for i, id := range order {
		if _, twice := place[id]; !twice {
			place[id] = i
		}
	}
	rank := func(c Channel) int {
		if i, ok := place[c.ID]; ok {
			return i
		}
		return len(order)
	}
	slices.SortStableFunc(channels, func(a, b Channel) int { return cmp.Compare(rank(a), rank(b)) })
	return nil
}
