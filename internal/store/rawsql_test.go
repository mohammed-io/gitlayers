package store

import "database/sql"

// Test-only raw access. Tests seed and inspect rows with plain SQL on the
// pool (the one place database/sql still appears, and only in tests); the
// production API is the typed methods above.

func (d *DB) Exec(query string, args ...any) (sql.Result, error) {
	return d.conn.Pool().Exec(query, args...)
}

func (d *DB) Query(query string, args ...any) (*sql.Rows, error) {
	return d.conn.Pool().Query(query, args...)
}

func (d *DB) QueryRow(query string, args ...any) *sql.Row {
	return d.conn.Pool().QueryRow(query, args...)
}
