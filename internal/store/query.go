package store

import (
	"context"

	"go.laravel.com/db"
)

// Queries run through Laravel's db package. A context bound to the store's
// pool runs each statement on its own connection; inside a transaction the
// callback receives a context that carries the transaction, and every helper
// below joins it.

// bind returns ctx carrying the store's connection pool.
func (d *DB) bind(ctx context.Context) context.Context {
	return d.conn.Context(ctx)
}

// inTx runs fn in a write transaction on the store's pool. Laravel opens it
// with the driver's immediate lock, so a transaction that reads before it
// writes never fails on lock upgrade.
func (d *DB) inTx(fn func(ctx context.Context) error) error {
	return db.Transaction(d.bind(context.Background()), fn)
}

// execRows runs a statement and reports how many rows it changed.
func execRows(ctx context.Context, query string, args ...any) (int64, error) {
	res, err := db.Exec(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// selectRows returns every row of query scanned into T.
func selectRows[T any](ctx context.Context, query string, args ...any) ([]T, error) {
	return db.Select[T](ctx, query, args...)
}

// selectRow returns the first row of query scanned into T. A query with no
// rows is reported as ErrNotFound, so callers match one error value.
func selectRow[T any](ctx context.Context, query string, args ...any) (T, error) {
	row, err := db.SelectOne[T](ctx, query, args...)
	if db.IsNotFound(err) {
		return row, ErrNotFound
	}
	return row, err
}

// execInsertID runs an INSERT and returns the new row's id.
func execInsertID(ctx context.Context, query string, args ...any) (int64, error) {
	res, err := db.Exec(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// Context returns ctx carrying the store's connection, for code that runs
// Laravel's db functions against the store (tests seeding rows).
func (d *DB) Context(ctx context.Context) context.Context {
	return d.bind(ctx)
}
