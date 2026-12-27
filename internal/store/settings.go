package store

import (
	"database/sql"
	"errors"
)

// setting returns "" for one that nobody has changed.
func setting(db querier, name string) (value string, err error) {
	err = db.QueryRow(`SELECT value FROM settings WHERE name = ?`, name).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return value, err
}

func (s *Store) set(name, value string) error {
	_, err := s.db.Exec(`INSERT INTO settings (name, value) VALUES (?1, ?2) ON CONFLICT DO UPDATE SET value = ?2`, name, value)
	return err
}

// KeepsRunning tells whether Sept goes on when its window closes, which it does unless
// someone turned that off.
func (s *Store) KeepsRunning() (bool, error) {
	value, err := setting(s.db, "keep-running")
	return value != "off", err
}

func (s *Store) SetKeepsRunning(on bool) error {
	if on {
		return s.set("keep-running", "on")
	}
	return s.set("keep-running", "off")
}
