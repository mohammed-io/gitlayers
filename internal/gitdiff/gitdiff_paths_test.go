package gitdiff

import "testing"

// Path resolution must agree with what git writes for names containing
// spaces, quoted names, mode-only and binary entries, and added lines whose
// text begins with "++ ".
func TestParseUnifiedResolvesGitNamesExactly(t *testing.T) {
	cases := []struct {
		name      string
		diff      string
		path      string
		oldPath   string
		status    string
		hunks     int
		additions int
	}{
		{
			name: "space in name keeps the tab-suffixed +++ name resolved",
			diff: "diff --git a/dir/expo-symbol 2.svg b/dir/expo-symbol 2.svg\n" +
				"new file mode 100644\n--- /dev/null\n+++ b/dir/expo-symbol 2.svg\t\n" +
				"@@ -0,0 +1 @@\n+<svg/>\n",
			path: "dir/expo-symbol 2.svg", oldPath: "dir/expo-symbol 2.svg", status: "added", hunks: 1, additions: 1,
		},
		{
			name: "binary entry without +++ line uses the header",
			diff: "diff --git a/assets/a b.png b/assets/a b.png\nnew file mode 100644\nindex 0000000..1111111\n" +
				"Binary files /dev/null and b/assets/a b.png differ\n",
			path: "assets/a b.png", oldPath: "assets/a b.png", status: "added", hunks: 0,
		},
		{
			name: "mode-only change has no hunks",
			diff: "diff --git a/run.sh b/run.sh\nold mode 100644\nnew mode 100755\n",
			path: "run.sh", oldPath: "run.sh", status: "modified", hunks: 0,
		},
		{
			name: "rename with spaces uses rename lines",
			diff: "diff --git a/old x.txt b/new x.txt\nsimilarity index 90%\nrename from old x.txt\nrename to new x.txt\n" +
				"--- a/old x.txt\n+++ b/new x.txt\n@@ -1 +1 @@\n-a\n+b\n",
			path: "new x.txt", oldPath: "old x.txt", status: "renamed", hunks: 1, additions: 1,
		},
		{
			name: "C-quoted name is unquoted",
			diff: "diff --git \"a/caf\\303\\251.txt\" \"b/caf\\303\\251.txt\"\nnew file mode 100644\n" +
				"--- /dev/null\n+++ \"b/caf\\303\\251.txt\"\n@@ -0,0 +1 @@\n+x\n",
			path: "café.txt", oldPath: "café.txt", status: "added", hunks: 1, additions: 1,
		},
		{
			name: "added line starting with ++ stays a hunk line",
			diff: "diff --git a/c.txt b/c.txt\n--- a/c.txt\n+++ b/c.txt\n@@ -1 +1,2 @@\n keep\n+++ not a header\n",
			path: "c.txt", oldPath: "c.txt", status: "modified", hunks: 1, additions: 1,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			files := ParseUnified(tc.diff)
			if len(files) != 1 {
				t.Fatalf("files = %d, want 1", len(files))
			}
			f := files[0]
			if f.Path != tc.path {
				t.Errorf("Path = %q, want %q", f.Path, tc.path)
			}
			if f.OldPath != tc.oldPath {
				t.Errorf("OldPath = %q, want %q", f.OldPath, tc.oldPath)
			}
			if f.Status != tc.status {
				t.Errorf("Status = %q, want %q", f.Status, tc.status)
			}
			if len(f.Hunks) != tc.hunks {
				t.Errorf("hunks = %d, want %d", len(f.Hunks), tc.hunks)
			}
			if f.Additions != tc.additions {
				t.Errorf("Additions = %d, want %d", f.Additions, tc.additions)
			}
		})
	}
}

// A bounded diff appends budget markers after a section's last hunk. They
// are not diff text: the hunk must keep exactly its own lines.
func TestParseUnifiedIgnoresBudgetMarkerAfterHunk(t *testing.T) {
	diff := "diff --git a/m.txt b/m.txt\n--- a/m.txt\n+++ b/m.txt\n@@ -1,2 +1,2 @@\n keep\n-a\n+b\n" +
		"[letsreview] context budget: other.txt omitted (12 bytes); metadata in manifest.json\n"
	files := ParseUnified(diff)
	if len(files) != 1 || len(files[0].Hunks) != 1 {
		t.Fatalf("files/hunks = %d/%v, want one file with one hunk", len(files), files)
	}
	if got := len(files[0].Hunks[0].Lines); got != 3 {
		t.Fatalf("hunk lines = %d, want 3 (marker must not become a context line)", got)
	}
}
