package store

import (
	"database/sql"
	"sync"
)

// prepared keeps every statement that reads, by its text. The page's state needs the same ones
// again and again, and SQLite takes longer to prepare one than to run it. So data doesn't belong in
// a text. And write LIMIT ? + 0, as SQLite prepares a statement again when it can plan by the number.
type prepared struct {
	*sql.DB
	kept sync.Map
}

func (p *prepared) stmt(query string) (*sql.Stmt, error) {
	if stmt, ok := p.kept.Load(query); ok {
		return stmt.(*sql.Stmt), nil
	}
	stmt, err := p.Prepare(query)
	if err == nil {
		p.kept.Store(query, stmt)
	}
	return stmt, err
}

func (p *prepared) Query(query string, args ...any) (*sql.Rows, error) {
	stmt, err := p.stmt(query)
	if err != nil {
		return nil, err
	}
	return stmt.Query(args...)
}

func (p *prepared) QueryRow(query string, args ...any) *sql.Row {
	stmt, err := p.stmt(query)
	if err != nil {
		return p.DB.QueryRow(query, args...) // which gives the same error
	}
	return stmt.QueryRow(args...)
}
