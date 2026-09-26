package store

import (
	"database/sql"
	"errors"
	"strings"
)

// Direct tells whether the user wants to be connected to others directly.
func (s *Store) Direct() (bool, error) {
	var value string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE name = 'direct'`).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return value == "on", err
}

// SetDirect also forgets where others are when it is turned off.
func (s *Store) SetDirect(on bool) error {
	return s.tx(func(tx *sql.Tx) error {
		if on {
			_, err := tx.Exec(`INSERT INTO settings (name, value) VALUES ('direct', 'on') ON CONFLICT DO UPDATE SET value = 'on'`)
			return err
		}
		_, err := tx.Exec(`DELETE FROM settings WHERE name = 'direct'; DELETE FROM addresses`)
		return err
	})
}

// Addresses returns where people were when we were last connected to them, by key.
func (s *Store) Addresses() (map[string][]string, error) {
	rows, err := s.db.Query(`SELECT key, list FROM addresses`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]string{}
	for rows.Next() {
		var key, list string
		if err := rows.Scan(&key, &list); err != nil {
			return nil, err
		}
		out[key] = strings.Fields(list)
	}
	return out, rows.Err()
}

func (s *Store) SetAddresses(key string, list []string) error {
	_, err := s.db.Exec(`INSERT INTO addresses (key, list) VALUES (?1, ?2) ON CONFLICT DO UPDATE SET list = ?2`,
		key, strings.Join(list, " "))
	return err
}
