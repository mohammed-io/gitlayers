package layergen

import (
	"strings"
	"testing"
)

// lockSection wraps one file's hunks as a diff section the deps step reads.
func lockSection(file, hunks string) string {
	return "diff --git a/" + file + " b/" + file + "\n--- a/" + file + "\n+++ b/" + file + "\n" + hunks
}

type wantDep struct {
	line     int
	severity string
	title    string // a substring of the finding title
	question bool
}

func checkDeps(t *testing.T, got []depFinding, want []wantDep) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("findings = %d, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		g := got[i]
		if g.Line != w.line || g.Severity != w.severity || !strings.Contains(g.Title, w.title) {
			t.Fatalf("finding %d = line %d %s %q, want line %d %s containing %q", i, g.Line, g.Severity, g.Title, w.line, w.severity, w.title)
		}
		if (g.Question != "") != w.question {
			t.Fatalf("finding %d question = %q, want question=%v", i, g.Question, w.question)
		}
	}
}

func TestDepsSignalsInPackageLock(t *testing.T) {
	cases := []struct {
		name  string
		hunks string
		want  []wantDep
	}{
		{
			name: "plain http source added",
			hunks: `@@ -20,5 +20,5 @@
     "node_modules/left-pad": {
-      "version": "1.3.0",
-      "resolved": "https://registry.npmjs.org/left-pad/-/left-pad-1.3.0.tgz"
+      "version": "1.3.0",
+      "resolved": "http://registry.npmjs.org/left-pad/-/left-pad-1.3.0.tgz"
     },
`,
			want: []wantDep{{line: 22, severity: "major", title: "plain HTTP: node_modules/left-pad"}},
		},
		{
			name: "new package from a private registry asks a question",
			hunks: `@@ -40,0 +41,4 @@
+    "node_modules/acme-core": {
+      "version": "2.0.0",
+      "resolved": "https://npm.acme.internal/acme-core/-/acme-core-2.0.0.tgz",
+      "integrity": "sha512-X"
`,
			want: []wantDep{{line: 43, severity: "minor", title: "non-default source", question: true}},
		},
		{
			name: "private registry the old side already used is fine",
			hunks: `@@ -50,3 +50,3 @@
     "node_modules/acme-core": {
-      "version": "2.0.0",
-      "resolved": "https://npm.acme.internal/acme-core/-/acme-core-2.0.0.tgz"
+      "version": "2.0.1",
+      "resolved": "https://npm.acme.internal/acme-core/-/acme-core-2.0.1.tgz"
     },
`,
			want: nil,
		},
		{
			name: "integrity changed while the version stayed",
			hunks: `@@ -60,4 +60,4 @@
     "node_modules/left-pad": {
       "version": "1.3.0",
       "resolved": "https://registry.npmjs.org/left-pad/-/left-pad-1.3.0.tgz",
-      "integrity": "sha512-OLD"
+      "integrity": "sha512-NEW"
     },
`,
			want: []wantDep{{line: 63, severity: "major", title: "Checksum changed"}},
		},
		{
			name: "install script newly recorded",
			hunks: `@@ -70,3 +70,4 @@
     "node_modules/esbuild": {
       "version": "0.20.0",
+      "hasInstallScript": true,
       "resolved": "https://registry.npmjs.org/esbuild/-/esbuild-0.20.0.tgz",
`,
			want: []wantDep{{line: 72, severity: "major", title: "Install script added", question: true}},
		},
		{
			name: "major version downgrade",
			hunks: `@@ -80,3 +80,3 @@
     "node_modules/lib": {
-      "version": "2.1.0",
+      "version": "1.9.4",
       "resolved": "https://registry.npmjs.org/lib/-/lib-2.1.0.tgz",
`,
			want: []wantDep{{line: 81, severity: "major", title: "Major version downgrade"}},
		},
		{
			name: "unchanged package produces nothing",
			hunks: `@@ -90,3 +90,3 @@
     "node_modules/lib": {
       "version": "2.1.0",
       "resolved": "https://registry.npmjs.org/lib/-/lib-2.1.0.tgz"
`,
			want: nil,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := analyzeDeps(lockSection("package-lock.json", c.hunks))
			checkDeps(t, got, c.want)
		})
	}
}

func TestDepsSignalsInYarnLock(t *testing.T) {
	cases := []struct {
		name  string
		hunks string
		want  []wantDep
	}{
		{
			name: "integrity changed while the version stayed",
			hunks: `@@ -4,5 +4,5 @@
 left-pad@^1.3.0:
   version "1.3.0"
   resolved "https://registry.yarnpkg.com/left-pad/-/left-pad-1.3.0.tgz#abc"
-  integrity sha512-OLD
+  integrity sha512-NEW
`,
			want: []wantDep{{line: 7, severity: "major", title: "Checksum changed"}},
		},
		{
			name: "scoped package moves to a private registry",
			hunks: `@@ -10,3 +10,3 @@
 "@acme/util@^1.0.0":
   version "1.0.0"
-  resolved "https://registry.yarnpkg.com/@acme/util/-/util-1.0.0.tgz"
+  resolved "https://npm.acme.internal/@acme/util/-/util-1.0.0.tgz"
`,
			want: []wantDep{{line: 12, severity: "minor", title: "@acme/util", question: true}},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := analyzeDeps(lockSection("yarn.lock", c.hunks))
			checkDeps(t, got, c.want)
		})
	}
}

func TestDepsSignalsInGoSum(t *testing.T) {
	cases := []struct {
		name  string
		hunks string
		want  []wantDep
	}{
		{
			name: "module hash changed for the same version",
			hunks: `@@ -1,2 +1,2 @@
-github.com/x/y v1.2.3 h1:OLDHASH=
+github.com/x/y v1.2.3 h1:NEWHASH=
 github.com/x/y v1.2.3/go.mod h1:abc=
`,
			want: []wantDep{{line: 1, severity: "major", title: "Checksum changed"}},
		},
		{
			name: "module moves to a lower major version",
			hunks: `@@ -5,1 +5,1 @@
-github.com/a/b v2.0.0 h1:x=
+github.com/a/b v1.9.0 h1:y=
`,
			want: []wantDep{{line: 5, severity: "major", title: "Major version downgrade"}},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			checkDeps(t, analyzeDeps(lockSection("go.sum", c.hunks)), c.want)
		})
	}
}

func TestDepsSignalsInCargoLock(t *testing.T) {
	cases := []struct {
		name  string
		hunks string
		want  []wantDep
	}{
		{
			name: "a version bump is not a checksum change",
			hunks: `@@ -5,6 +5,6 @@
 [[package]]
 name = "serde"
-version = "1.0.150"
+version = "1.0.151"
 source = "registry+https://github.com/rust-lang/crates.io-index"
-checksum = "OLD"
+checksum = "NEW"
`,
			want: nil,
		},
		{
			name: "crate moves from the crates index to a git source",
			hunks: `@@ -20,3 +20,3 @@
 [[package]]
 name = "foo"
-source = "registry+https://github.com/rust-lang/crates.io-index"
+source = "git+https://github.com/me/foo#abc123"
 version = "0.1.0"
`,
			want: []wantDep{{line: 22, severity: "minor", title: "non-default source", question: true}},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			checkDeps(t, analyzeDeps(lockSection("Cargo.lock", c.hunks)), c.want)
		})
	}
}

// Lockfiles without an analyzer, and sections that are not lockfiles, are
// skipped: no finding, whatever their content.
func TestDepsSkipsUnanalysedLockfiles(t *testing.T) {
	hunks := `@@ -1,1 +1,1 @@
-  "resolved": "http://plain.example/x.tgz"
+  "resolved": "http://plain.example/y.tgz"
`
	for _, file := range []string{"pnpm-lock.yaml", "bun.lock", "Gemfile.lock", "poetry.lock"} {
		if got := analyzeDeps(lockSection(file, hunks)); len(got) != 0 {
			t.Fatalf("%s: findings = %+v, want none", file, got)
		}
	}
	if got := analyzeDeps(lockSection("main.go", hunks)); len(got) != 0 {
		t.Fatalf("a source file must not be analysed as a lockfile: %+v", got)
	}
}

func TestDepsNoLockfileChangedIsEmpty(t *testing.T) {
	if got := analyzeDeps(""); len(got) != 0 {
		t.Fatalf("empty lock sections produced findings: %+v", got)
	}
}

func TestMajorOf(t *testing.T) {
	cases := map[string]int{"v2.1.0": 2, "1.9.4": 1, "0.20.0-beta": 0, "latest": -1}
	for in, want := range cases {
		if got := majorOf(in); got != want {
			t.Fatalf("majorOf(%q) = %d, want %d", in, got, want)
		}
	}
}
