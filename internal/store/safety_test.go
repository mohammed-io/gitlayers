package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSingleOwnerLock(t *testing.T) {
	t.Run("second open on the same file fails fast with ErrDatabaseLocked", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "x.db")
		owner := openAt(t, path)
		lockSidecar := lockPath(path)
		assertFileMode(t, lockSidecar, 0o600)

		second, err := Open(path)
		if err == nil {
			second.Close()
			t.Fatal("second open succeeded while owner holds the lock")
		}
		if !errors.Is(err, ErrDatabaseLocked) {
			t.Fatalf("error %v is not ErrDatabaseLocked", err)
		}
		if !strings.Contains(err.Error(), "database in use by another letsreview process") {
			t.Fatalf("error %q must describe the single-owner conflict", err)
		}
		if !strings.Contains(err.Error(), fmt.Sprint(os.Getpid())) {
			t.Fatalf("error %q must name the owning pid %d", err, os.Getpid())
		}
		if !strings.Contains(err.Error(), "letsreview -a") {
			t.Fatalf("error %q must point at the join flow", err)
		}

		// The owner keeps working; the refused open changed nothing.
		if !tableExists(t, owner, "projects") {
			t.Fatal("owner lost its schema after a refused open")
		}
		if err := owner.Close(); err != nil {
			t.Fatalf("owner close: %v", err)
		}

		after, err := Open(path)
		if err != nil {
			t.Fatalf("open after owner released: %v", err)
		}
		defer after.Close()
		if !tableExists(t, after, "projects") {
			t.Fatal("projects table missing after reopening")
		}
	})

	t.Run("a different file is unaffected", func(t *testing.T) {
		dir := t.TempDir()
		first := openAt(t, filepath.Join(dir, "one.db"))
		defer first.Close()
		second := openAt(t, filepath.Join(dir, "two.db"))
		defer second.Close()
		if !tableExists(t, second, "projects") {
			t.Fatal("second store is missing its schema")
		}
	})

	t.Run("in-memory opens are never locked", func(t *testing.T) {
		first := openAt(t, ":memory:")
		defer first.Close()
		second := openAt(t, ":memory:")
		defer second.Close()
	})
}
