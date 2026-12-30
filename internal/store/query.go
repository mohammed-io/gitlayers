package store

import (
	"context"
	"fmt"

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

// execRows runs a raw statement and reports how many rows it changed. It
// remains for the few statements Laravel's query builder cannot express
// (the conditional GitHub delivery upsert).
func execRows(ctx context.Context, query string, args ...any) (int64, error) {
	res, err := db.Exec(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// Context returns ctx carrying the store's connection, for code that runs
// Laravel's db functions against the store (tests seeding rows).
func (d *DB) Context(ctx context.Context) context.Context {
	return d.bind(ctx)
}

// notFound maps Laravel's missing-row error to ErrNotFound.
func notFound(err error) error {
	if db.IsNotFound(err) {
		return ErrNotFound
	}
	return err
}

// checkedUpdate wraps an UPDATE count and maps zero affected rows to
// ErrNotFound, like the single-row update helpers.
func checkedUpdate(what string, n int64, err error) error {
	if err != nil {
		return fmt.Errorf("store: %s: %w", what, err)
	}
	if n == 0 {
		return fmt.Errorf("store: %s: %w", what, ErrNotFound)
	}
	return nil
}

// checkedDelete wraps a single-row DELETE count and maps zero affected rows
// to ErrNotFound.
func checkedDelete(what string, n int64, err error) error {
	return checkedUpdate(what, n, err)
}
