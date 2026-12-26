// Package storetest seeds and reads back store rows in tests with plain SQL,
// through Laravel's db package. Production code never uses it.
package storetest

import (
	"context"
	"testing"

	"go.laravel.com/db"

	"github.com/mohammed-io/letsreview/internal/store"
)

// Exec runs one statement and fails the test on error.
func Exec(t testing.TB, d *store.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(d.Context(context.Background()), query, args...); err != nil {
		t.Fatalf("exec %q: %v", query, err)
	}
}

// Count returns the single integer a query selects.
func Count(t testing.TB, d *store.DB, query string, args ...any) int64 {
	t.Helper()
	n, err := db.SelectOne[int64](d.Context(context.Background()), query, args...)
	if err != nil {
		t.Fatalf("count %q: %v", query, err)
	}
	return n
}

// Strings returns the first column of every row a query selects.
func Strings(t testing.TB, d *store.DB, query string, args ...any) []string {
	t.Helper()
	out, err := db.Select[string](d.Context(context.Background()), query, args...)
	if err != nil {
		t.Fatalf("select %q: %v", query, err)
	}
	return out
}

// One returns the first row of a query scanned into T.
func One[T any](t testing.TB, d *store.DB, query string, args ...any) T {
	t.Helper()
	out, err := db.SelectOne[T](d.Context(context.Background()), query, args...)
	if err != nil {
		t.Fatalf("select one %q: %v", query, err)
	}
	return out
}

// ExecErr runs one statement and returns its error, for seeding that the test
// checks itself.
func ExecErr(d *store.DB, query string, args ...any) error {
	_, err := db.Exec(d.Context(context.Background()), query, args...)
	return err
}

// CommentAnchor is the anchoring columns of one comment: NULL links are nil.
type CommentAnchor struct {
	SessionID  *string `db:"session_id"`
	BranchID   *int64  `db:"branch_id"`
	BranchName string  `db:"branch_name"`
}

// DeliveryText is the text columns of one GitHub delivery row.
type DeliveryText struct {
	Body            string `db:"body"`
	Error           string `db:"error"`
	GitHubCommentID string `db:"github_comment_id"`
	HTMLURL         string `db:"html_url"`
}
