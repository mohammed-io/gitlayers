package changestack

import (
	"testing"
)

func TestBuildProductAndTestLineCounts(t *testing.T) {
	raw := "diff --git a/src/retry.ts b/src/retry.ts\n" +
		"--- a/src/retry.ts\n" +
		"+++ b/src/retry.ts\n" +
		"@@ -1,2 +1,4 @@\n" +
		" context\n" +
		"-const old = 1\n" +
		"+const next = 2\n" +
		"+const more = 3\n" +
		"@@ -10,2 +12,6 @@\n" +
		" function existing() {}\n" +
		"+describe('retry', () => {\n" +
		"+  it('works', () => {\n" +
		"+    expect(1).toBe(1);\n" +
		"+  });\n" +
		"+});\n" +
		"diff --git a/src/retry_test.go b/src/retry_test.go\n" +
		"--- a/src/retry_test.go\n" +
		"+++ b/src/retry_test.go\n" +
		"@@ -1,2 +1,3 @@\n" +
		" package retry\n" +
		"-var old = 1\n" +
		"+var next = 2\n" +
		"+var other = 3\n" +
		"diff --git a/src/extra.ts b/src/extra.ts\n" +
		"--- a/src/extra.ts\n" +
		"+++ b/src/extra.ts\n" +
		"@@ -1,1 +1,3 @@\n" +
		" const a = 1;\n" +
		"+const b = 2;\n" +
		"+const c = 3;\n"
	layersJSON := testLayersJSON(t, `{
		"layers": [{
			"id": 1,
			"title": "Retry policy",
			"description": "Retry changes",
			"files": [
				{"path": "src/retry.ts", "status": "modified", "added": 7, "deleted": 1, "summary": "s"},
				{"path": "src/retry_test.go", "status": "modified", "added": 2, "deleted": 1, "summary": "s"}
			]
		}],
		"overview": {"totals": {"files": 3, "added": 9, "removed": 2}, "summary": {"whatChanged": "w", "whyItMatters": "m", "risk": "Low risk"}}
	}`)

	stack := Build(raw, layersJSON, nil, RepoMeta{Repo: "demo", Branch: "main"})
	if len(stack.Layers) != 2 {
		t.Fatalf("expected named layer + Additional changes, got %d layers", len(stack.Layers))
	}
	layer := stack.Layers[0]
	if layer.Additions != 9 || layer.Deletions != 2 {
		t.Fatalf("layer totals = +%d −%d, want +9 −2", layer.Additions, layer.Deletions)
	}
	if layer.TestAdditions != 7 || layer.TestDeletions != 1 {
		t.Fatalf("layer test counts = +%d −%d, want +7 −1", layer.TestAdditions, layer.TestDeletions)
	}
	product := layer.Files[0]
	if product.TestAdded != 5 || product.TestDeleted != 0 {
		t.Fatalf("product file test lines = +%d −%d, want +5 −0", product.TestAdded, product.TestDeleted)
	}
	if product.Added-product.TestAdded != 2 || product.Deleted-product.TestDeleted != 1 {
		t.Fatalf("product counts = +%d −%d, want +2 −1", product.Added-product.TestAdded, product.Deleted-product.TestDeleted)
	}
	testFile := layer.Files[1]
	if testFile.TestAdded != 2 || testFile.TestDeleted != 1 {
		t.Fatalf("test file test lines = +%d −%d, want +2 −1", testFile.TestAdded, testFile.TestDeleted)
	}
	additional := stack.Layers[1]
	if additional.Additions != 2 || additional.Deletions != 0 || additional.TestAdditions != 0 || additional.TestDeletions != 0 {
		t.Fatalf("uncovered layer counts = total +%d −%d test +%d −%d", additional.Additions, additional.Deletions, additional.TestAdditions, additional.TestDeletions)
	}
	summarized := stack.Summarized()
	if summarized.Layers[0].TestAdditions != 7 || summarized.Layers[0].TestDeletions != 1 {
		t.Fatalf("Summarized dropped layer test counts: +%d −%d", summarized.Layers[0].TestAdditions, summarized.Layers[0].TestDeletions)
	}
	if summarized.Layers[0].Files[0].TestAdded != 5 {
		t.Fatalf("Summarized dropped per-file test counts: +%d", summarized.Layers[0].Files[0].TestAdded)
	}
}

func TestTestFileMarkerClassification(t *testing.T) {
	cases := []struct {
		name     string
		raw      string
		wantTest bool
	}{
		{
			name: "test file path",
			raw: "diff --git a/pkg/foo_test.go b/pkg/foo_test.go\n" +
				"--- a/pkg/foo_test.go\n+++ b/pkg/foo_test.go\n" +
				"@@ -1,2 +1,3 @@\n package pkg\n-var old = 1\n+var next = 2\n+var more = 3\n",
			wantTest: true,
		},
		{
			name: "inline test block in source file",
			raw: "diff --git a/src/foo.ts b/src/foo.ts\n" +
				"--- a/src/foo.ts\n+++ b/src/foo.ts\n" +
				"@@ -10,2 +10,7 @@\n const a = 1;\n" +
				"+describe('foo', () => {\n+  it('works', () => {\n+    expect(a).toBe(1);\n+  });\n+});\n",
			wantTest: true,
		},
		{
			name: "rust cfg test block",
			raw: "diff --git a/src/lib.rs b/src/lib.rs\n" +
				"--- a/src/lib.rs\n+++ b/src/lib.rs\n" +
				"@@ -1,2 +1,7 @@\n pub fn add(a: i32, b: i32) -> i32 { a + b }\n" +
				"+#[cfg(test)]\n+mod tests {\n+    #[test]\n+    fn works() { assert_eq!(1, 1); }\n+}\n",
			wantTest: true,
		},
		{
			name: "python inline test",
			raw: "diff --git a/pkg/mod.py b/pkg/mod.py\n" +
				"--- a/pkg/mod.py\n+++ b/pkg/mod.py\n" +
				"@@ -1,3 +1,5 @@\n def helper():\n     return 1\n+\n+def test_helper():\n+    assert helper() == 1\n",
			wantTest: true,
		},
		{
			name: "hunk header names enclosing test function",
			raw: "diff --git a/src/helpers.go b/src/helpers.go\n" +
				"--- a/src/helpers.go\n+++ b/src/helpers.go\n" +
				"@@ -40,2 +40,4 @@ func TestHelper(t *testing.T) {\n" +
				" \tif err != nil {\n+\t\tt.Fatal(err)\n+\t}\n",
			wantTest: true,
		},
		{
			name: "partially test hunk stays product",
			raw: "diff --git a/src/foo.ts b/src/foo.ts\n" +
				"--- a/src/foo.ts\n+++ b/src/foo.ts\n" +
				"@@ -20,3 +20,8 @@\n" +
				"+function helper() { return 2; }\n" +
				"+describe('foo', () => {\n+  it('works', () => {\n+    expect(1).toBe(1);\n+  });\n+});\n",
			wantTest: false,
		},
		{
			name: "test block followed by production change stays product",
			raw: "diff --git a/src/foo.ts b/src/foo.ts\n" +
				"--- a/src/foo.ts\n+++ b/src/foo.ts\n" +
				"@@ -30,3 +30,5 @@\n describe('foo', () => {\n" +
				"+  expect(1).toBe(1);\n+});\n+const production = 2;\n",
			wantTest: false,
		},
		{
			name: "ordinary production hunk",
			raw: "diff --git a/src/foo.ts b/src/foo.ts\n" +
				"--- a/src/foo.ts\n+++ b/src/foo.ts\n" +
				"@@ -5,2 +5,3 @@\n const a = 1;\n+const b = 2;\n",
			wantTest: false,
		},
		{
			name: "test directory path",
			raw: "diff --git a/e2e/flow.ts b/e2e/flow.ts\n" +
				"--- a/e2e/flow.ts\n+++ b/e2e/flow.ts\n" +
				"@@ -1,1 +1,2 @@\n export {};\n+export const ok = true;\n",
			wantTest: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			files := parseDiff(tc.raw)
			if len(files) != 1 {
				t.Fatalf("expected one parsed file, got %d", len(files))
			}
			f := files[0]
			if tc.wantTest {
				if f.testAdded != f.added || f.testDeleted != f.deleted || f.added+f.deleted == 0 {
					t.Fatalf("test lines = +%d −%d, want all +%d −%d", f.testAdded, f.testDeleted, f.added, f.deleted)
				}
			} else if f.testAdded != 0 || f.testDeleted != 0 {
				t.Fatalf("product hunk counted as test: +%d −%d", f.testAdded, f.testDeleted)
			}
		})
	}
}

func TestTestFilePathRecognition(t *testing.T) {
	cases := []struct {
		path string
		want bool
	}{
		{"pkg/foo_test.go", true},
		{"src/app.test.tsx", true},
		{"src/app.spec.ts", true},
		{"tests/helper.ts", true},
		{"e2e/flow.ts", true},
		{"__tests__/app.ts", true},
		{"testdata/input.json", true},
		{"pkg/test_login.py", true},
		{"src/foo.snap", true},
		{"src/contest.ts", false},
		{"src/testing-utils.ts", false},
		{"specs/design.md", false},
		{"src/retry.ts", false},
	}
	for _, tc := range cases {
		if got := isTestFilePath(tc.path); got != tc.want {
			t.Errorf("isTestFilePath(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}
