package legacy

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDatabasePrefersWhatAlreadyExists(t *testing.T) {
	cases := []struct {
		name  string
		files []string
		want  string
	}{
		{"new install", nil, ".gitlayers/gitlayers-v2.db"},
		{"old database", []string{".letsreview/letsreview-v2.db"}, ".letsreview/letsreview-v2.db"},
		{"new database wins", []string{".letsreview/letsreview-v2.db", ".gitlayers/gitlayers-v2.db"}, ".gitlayers/gitlayers-v2.db"},
		{"empty new directory", []string{".letsreview/letsreview-v2.db", ".gitlayers/config.toml"}, ".letsreview/letsreview-v2.db"},
		{"old directory without a database", []string{".letsreview/config.toml"}, ".letsreview/gitlayers-v2.db"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			for _, f := range c.files {
				path := filepath.Join(home, f)
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if got, want := Database(home), filepath.Join(home, c.want); got != want {
				t.Fatalf("Database = %s, want %s", got, want)
			}
		})
	}
}

func TestEnvCopiesOldNamesWithoutOverriding(t *testing.T) {
	t.Setenv("LETSREVIEW_DB", "old.db")
	t.Setenv("LETSREVIEW_LOG", "debug")
	t.Setenv("GITLAYERS_LOG", "warn")
	t.Setenv("GITLAYERS_DB", "")
	os.Unsetenv("GITLAYERS_DB")

	Env()

	if got := os.Getenv("GITLAYERS_DB"); got != "old.db" {
		t.Errorf("GITLAYERS_DB = %q, want old.db", got)
	}
	if got := os.Getenv("GITLAYERS_LOG"); got != "warn" {
		t.Errorf("GITLAYERS_LOG = %q, want warn", got)
	}
}
