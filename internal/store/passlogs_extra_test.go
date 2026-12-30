package store

import (
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestAppendPassLogEmptyChunkIsNoOpAndTruncatedSticks(t *testing.T) {
	db := openFile(t)
	pid, bid := seedProjectBranch(t, db, t.TempDir(), "main")
	rowID := seedRun(t, db, pid, bid, "log-extra", time.Now())

	if err := db.AppendPassLog(rowID, "layers", ""); err != nil {
		t.Fatalf("empty chunk: %v", err)
	}
	if _, err := db.GetPassLog(rowID, "layers"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("empty append created a row: %v, want ErrNotFound", err)
	}
	huge := strings.Repeat("x", MaxRawOutputBytes+100)
	if err := db.AppendPassLog(rowID, "layers", huge); err != nil {
		t.Fatal(err)
	}
	got, err := db.GetPassLog(rowID, "layers")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Truncated || got.Pass != "layers" || got.UpdatedAt == 0 {
		t.Fatalf("truncated log metadata = %+v", got)
	}
	if err := db.AppendPassLog(rowID, "layers", "after"); err != nil {
		t.Fatal(err)
	}
	got, err = db.GetPassLog(rowID, "layers")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Truncated {
		t.Fatal("truncated flag cleared by a later small append")
	}
	if !strings.HasSuffix(got.Log, "after") || !strings.HasPrefix(got.Log, "[log truncated]\n") {
		t.Fatalf("log shape after second append: head %q tail %q", got.Log[:min(20, len(got.Log))], got.Log[max(0, len(got.Log)-10):])
	}
	if err := db.AppendPassLog(999, "layers", "x"); err == nil {
		t.Fatal("log for unknown run must violate the foreign key")
	}
}

func TestAppendPassLogTrimsAtUTF8Boundary(t *testing.T) {
	db := openFile(t)
	pid, bid := seedProjectBranch(t, db, t.TempDir(), "main")
	rowID := seedRun(t, db, pid, bid, "log-utf8", time.Now())

	// Each rune is 2 bytes; ensure the trim point lands mid-rune.
	chunk := strings.Repeat("é", MaxRawOutputBytes/2) + strings.Repeat("a", 10)
	if err := db.AppendPassLog(rowID, "review", chunk); err != nil {
		t.Fatal(err)
	}
	got, err := db.GetPassLog(rowID, "review")
	if err != nil {
		t.Fatal(err)
	}
	if !utf8.ValidString(got.Log) {
		t.Fatalf("trimmed log is not valid UTF-8 (len %d)", len(got.Log))
	}
	if !strings.HasSuffix(got.Log, strings.Repeat("a", 10)) {
		t.Fatal("tail lost after trimming")
	}
}
