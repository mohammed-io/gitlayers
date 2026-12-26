import test from "node:test";
import assert from "node:assert/strict";
import {
  fileProgress,
  fileStatusLetter,
  filterLayers,
  findingLabel,
  headerContext,
  initialExpandedFolders,
  layerCommentCount,
  layerLineCounts,
  layerProgress,
  layerProgressLabel,
  matchesPathQuery,
  sidebarFileTree,
  unresolvedByFile,
} from "../src/components/shell-model.ts";

function file(path: string, extra = {}) {
  return {
    path,
    lang: "ts",
    status: "modified",
    added: 3,
    deleted: 1,
    diff: "",
    ...extra,
  };
}

function layer(id: number, title: string, files: any[], extra = {}) {
  return {
    id,
    title,
    shortTitle: title,
    description: "",
    findings: 0,
    additions: 0,
    deletions: 0,
    files,
    diagrams: [],
    ...extra,
  };
}

test("matchesPathQuery consumes ordered segment prefixes", () => {
  assert.equal(matchesPathQuery("internal/client/retry.go", ""), true);
  assert.equal(matchesPathQuery("internal/client/retry.go", "client retry"), true);
  assert.equal(matchesPathQuery("internal/client/retry.go", "retry client"), false);
  assert.equal(matchesPathQuery("frontend/x/foobar.ts", "frontend foobar"), true);
  assert.equal(matchesPathQuery("foobar/frontend.ts", "frontend foobar"), false);
  assert.equal(matchesPathQuery("internal/client/retry.go", "ret"), true);
  assert.equal(matchesPathQuery("internal/client/retry.go", "clienty"), false);
});

test("filterLayers matches layer titles and changed file paths", () => {
  const layers = [
    layer(1, "Request validation", [file("internal/client/request.go")]),
    layer(2, "Retry policy", [file("internal/client/retry.go")]),
    layer(3, "Integration tests", [file("tests/retry_test.go")]),
  ];
  assert.deepEqual(
    filterLayers(layers, "retry").map((l) => l.id),
    [2, 3],
  );
  assert.deepEqual(
    filterLayers(layers, "policy").map((l) => l.id),
    [2],
  );
  assert.deepEqual(
    filterLayers(layers, "client policy").map((l) => l.id),
    [2],
  );
  assert.deepEqual(filterLayers(layers, "  ").map((l) => l.id), [1, 2, 3]);
  assert.deepEqual(filterLayers(layers, "missing"), []);
});

test("layerProgress reports reviewed layers, signed totals and labels", () => {
  const layers = [
    layer(1, "Request validation", [
      file("a.go", { added: 50, deleted: 10 }),
      file("b.go", { added: 37, deleted: 13 }),
    ]),
    layer(2, "Retry policy", [
      file("c.go", { added: 62, deleted: 8 }),
      file("d.go", { added: 4, deleted: 2 }),
    ]),
    layer(3, "Empty", []),
  ];
  const progress = layerProgress(layers, {
    "a.go": true,
    "b.go": true,
    "c.go": true,
  });
  assert.equal(progress.total, 3);
  assert.equal(progress.reviewed, 1);
  assert.deepEqual(
    progress.rows.map((row) => ({
      id: row.layer.id,
      viewed: row.viewedFiles,
      total: row.totalFiles,
      reviewed: row.reviewed,
      added: row.added,
      deleted: row.deleted,
      label: row.label,
    })),
    [
      { id: 1, viewed: 2, total: 2, reviewed: true, added: 87, deleted: 23, label: "2 files viewed" },
      { id: 2, viewed: 1, total: 2, reviewed: false, added: 66, deleted: 10, label: "1 of 2 files viewed" },
      { id: 3, viewed: 0, total: 0, reviewed: false, added: 0, deleted: 0, label: "0 files" },
    ],
  );
});

test("layerLineCounts splits product and test lines from total counts", () => {
  const mixed = layer(
    1,
    "Mixed change",
    [
      file("src/retry.ts", { added: 7, deleted: 3, testAdded: 5, testDeleted: 1 }),
      file("src/retry_test.go", { added: 2, deleted: 1, testAdded: 2, testDeleted: 1 }),
    ],
    { testAdditions: 7, testDeletions: 2 },
  );
  assert.deepEqual(layerLineCounts(mixed), {
    totalAdded: 9,
    totalDeleted: 4,
    testAdded: 7,
    testDeleted: 2,
    productAdded: 2,
    productDeleted: 2,
  });

  // Older payloads without layer test totals fall back to per-file markers.
  const filesOnly = layer(2, "Files only", [
    file("src/retry.ts", { added: 5, deleted: 3, testAdded: 4, testDeleted: 3 }),
  ]);
  assert.deepEqual(layerLineCounts(filesOnly), {
    totalAdded: 5,
    totalDeleted: 3,
    testAdded: 4,
    testDeleted: 3,
    productAdded: 1,
    productDeleted: 0,
  });

  // Counts clamp to the layer total and never go negative.
  const clamped = layer(3, "Clamped", [file("src/a.ts", { added: 2, deleted: 1 })], {
    testAdditions: 99,
    testDeletions: 99,
  });
  assert.deepEqual(layerLineCounts(clamped), {
    totalAdded: 2,
    totalDeleted: 1,
    testAdded: 2,
    testDeleted: 1,
    productAdded: 0,
    productDeleted: 0,
  });
});

test("layerProgress carries product and test counts separately", () => {
  const mixed = layer(
    4,
    "Mixed change",
    [file("src/retry.ts", { added: 10, deleted: 4, testAdded: 3, testDeleted: 2 })],
    { testAdditions: 3, testDeletions: 2 },
  );
  const progress = layerProgress([mixed], {});
  assert.equal(progress.rows[0].added, 7);
  assert.equal(progress.rows[0].deleted, 2);
  assert.equal(progress.rows[0].testAdded, 3);
  assert.equal(progress.rows[0].testDeleted, 2);
});

test("layerProgressLabel handles singular, empty and partial states", () => {
  assert.equal(layerProgressLabel(4, 0), "4 files");
  assert.equal(layerProgressLabel(1, 0), "1 file");
  assert.equal(layerProgressLabel(3, 3), "3 files viewed");
  assert.equal(layerProgressLabel(1, 1), "1 file viewed");
  assert.equal(layerProgressLabel(2, 1), "1 of 2 files viewed");
  assert.equal(layerProgressLabel(0, 0), "0 files");
});

test("unresolved feedback counts ignore resolved comments and roll up per layer", () => {
  const feedback = [
    { id: "1", filePath: "a.go", resolved: false },
    { id: "2", filePath: "a.go", resolved: true },
    { id: "3", filePath: "b.go", resolved: false },
    { id: "4", filePath: "c.go", resolved: false },
  ];
  const counts = unresolvedByFile(feedback);
  assert.deepEqual(counts, { "a.go": 1, "b.go": 1, "c.go": 1 });
  const l1 = layer(1, "One", [file("a.go"), file("b.go")]);
  assert.equal(layerCommentCount(l1, counts), 2);
  assert.equal(layerCommentCount(layer(2, "Two", [file("z.go")]), counts), 0);
});

test("fileProgress marks viewed files and percent", () => {
  const files = [file("a"), file("b"), file("c"), file("d")];
  assert.deepEqual(fileProgress(files, { a: true, b: false, c: true }), {
    total: 4,
    viewed: 2,
    percent: 50,
  });
  assert.deepEqual(fileProgress([], {}), { total: 0, viewed: 0, percent: 0 });
});

test("fileStatusLetter maps changed statuses to git letters", () => {
  assert.equal(fileStatusLetter("added"), "A");
  assert.equal(fileStatusLetter("modified"), "M");
  assert.equal(fileStatusLetter("renamed"), "R");
  assert.equal(fileStatusLetter("deleted"), "D");
  assert.equal(fileStatusLetter("no-diff"), null);
  assert.equal(findingLabel(1), "1 finding");
  assert.equal(findingLabel(3), "3 findings");
});

test("sidebarFileTree filters ordered tokens and prunes empty folders", () => {
  const files = [
    file("internal/client/retry.go"),
    file("internal/client/request.go"),
    file("internal/transport/send.go"),
    file("cmd/main.go"),
    file("go.mod"),
  ];
  const full = sidebarFileTree(files, "");
  assert.deepEqual(
    full.map((node) => node.name),
    ["cmd", "internal", "go.mod"],
  );
  const filtered = sidebarFileTree(files, "client retry");
  assert.equal(filtered.length, 1);
  assert.equal(filtered[0].kind, "folder");
  assert.equal(filtered[0].name, "internal");
  if (filtered[0].kind === "folder") {
    assert.equal(filtered[0].children.length, 1);
    const client = filtered[0].children[0];
    assert.equal(client.kind, "folder");
    if (client.kind === "folder") {
      assert.deepEqual(
        client.children.map((node) => node.name),
        ["retry.go"],
      );
    }
  }
});

test("initialExpandedFolders reveals the selected file or first folder", () => {
  const files = [
    file("internal/client/retry.go"),
    file("internal/transport/send.go"),
    file("cmd/main.go"),
  ];
  const tree = sidebarFileTree(files, "");
  assert.deepEqual(initialExpandedFolders(tree, "internal/client/retry.go"), [
    "internal",
    "internal/client",
  ]);
  assert.deepEqual(initialExpandedFolders(tree), ["cmd"]);
  assert.deepEqual(initialExpandedFolders([]), []);
});

test("headerContext keeps the brand breadcrumb aligned with review mode", () => {
  const working = headerContext({
    title: "Working tree review",
    stackTitle: "Local changes in ooom",
    repo: "ooom",
    number: 1,
    owner: "local",
    branch: "feature/ui-ux",
    totalFiles: 12,
    openedBy: "me",
    updated: "now",
    state: "Open",
  });
  assert.equal(working.repo, "ooom");
  assert.equal(working.primary, "feature/ui-ux");
  assert.equal(working.suffix, "Working tree");

  const branch = headerContext({
    title: "Branch review",
    stackTitle: "retry-policy vs main",
    repo: "checkout",
    number: 2,
    owner: "local",
    branch: "retry-policy",
    totalFiles: 2,
    openedBy: "me",
    updated: "now",
    state: "Open",
  });
  assert.equal(branch.repo, "checkout");
  assert.equal(branch.primary, "retry-policy vs main");
  assert.equal(branch.suffix, "");
  assert.equal(headerContext(null).primary, "Loading review…");
});
