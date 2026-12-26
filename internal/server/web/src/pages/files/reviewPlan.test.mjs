import test from "node:test";
import assert from "node:assert/strict";
import {
  applyFilters,
  assessRisk,
  buildReviewPlan,
  matchesPathQuery,
  mechanicalReason,
  navigationFiles,
  renderedFiles,
  sensitivePath,
} from "./reviewPlan.ts";

function file(path, patch = {}) {
  return {
    path,
    lang: "ts",
    status: "modified",
    added: 1,
    deleted: 0,
    diff: "",
    ...patch,
  };
}

function finding(path, severity, patch = {}) {
  return {
    id: `${path}-${severity}`,
    severity,
    file: path,
    line: 1,
    title: "Finding",
    detail: "Detail",
    status: "open",
    labels: [],
    layerId: 1,
    ...patch,
  };
}

test("risk-first ordering puts findings, sensitive areas and big changes ahead of routine files, mechanical last", () => {
  const files = [
    file("src/util.ts", { added: 2 }),
    file("package-lock.json", { added: 300 }),
    file("src/auth/session.ts", { added: 5 }),
    file("src/payments/charge.ts", {
      added: 5,
      hunkSummaries: [{ start: 1, end: 5, severity: "high", text: "Moves money" }],
    }),
    file("src/edge.ts", { added: 3 }),
  ];
  const findings = [finding("src/edge.ts", "major")];
  const plan = buildReviewPlan(files, findings);

  assert.deepEqual(
    plan.ordered.map((p) => p.file.path),
    [
      "src/edge.ts",
      "src/payments/charge.ts",
      "src/auth/session.ts",
      "src/util.ts",
      "package-lock.json",
    ],
  );
  assert.equal(plan.ordered[0].bucket, "high");
  assert.equal(plan.ordered[1].bucket, "high");
  assert.equal(plan.ordered[2].bucket, "medium");
  assert.equal(plan.ordered[4].bucket, "mechanical");
});

test("mechanical detection covers lockfiles, generated output, snapshots, minified, vendored, whitespace and rename-only", () => {
  const cases = [
    ["package-lock.json", {}, "lockfile"],
    ["pnpm-lock.yaml", {}, "lockfile"],
    ["go.sum", {}, "lockfile"],
    ["dist/app.js", {}, "generated"],
    ["src/api/item.pb.go", {}, "generated"],
    ["src/zz_generated.foo.ts", {}, "generated"],
    ["web/__snapshots__/button.test.tsx.snap", {}, "snapshot"],
    ["assets/app.min.js", {}, "minified"],
    ["vendor/lib/x.go", {}, "vendored"],
    ["src/format.ts", { whitespaceOnly: true }, "whitespace"],
    ["src/old.ts", { status: "renamed", added: 0, deleted: 0 }, "rename"],
  ];
  for (const [path, patch, kind] of cases) {
    assert.equal(mechanicalReason(file(path, patch))?.kind, kind, path);
  }
  assert.equal(mechanicalReason(file("src/regular.ts")), null);
});

test("mechanical grouping never hides findings, notable summaries or sensitive paths", () => {
  const files = [
    file("package-lock.json", { added: 400 }),
    file("dist/app.js"),
    file("src/auth/generated/token.ts"),
    file("src/whitespace.ts", { whitespaceOnly: true }),
  ];
  const findings = [
    finding("package-lock.json", "major"),
    finding("src/whitespace.ts", "trivial"),
  ];
  const plan = buildReviewPlan(files, findings);
  const byPath = new Map(plan.ordered.map((p) => [p.file.path, p]));
  assert.equal(byPath.get("package-lock.json").mechanical, null);
  assert.equal(byPath.get("package-lock.json").bucket, "high");
  assert.equal(byPath.get("src/whitespace.ts").mechanical, null);
  assert.equal(byPath.get("src/auth/generated/token.ts").mechanical, null);
  assert.equal(byPath.get("src/auth/generated/token.ts").bucket, "medium");
  assert.equal(byPath.get("dist/app.js").bucket, "mechanical");
  assert.equal(plan.mechanical.count, 1);
});

test("mechanical group totals, breakdown and explicit expand keep files out of the default scroll", () => {
  const files = [
    file("yarn.lock", { added: 10, deleted: 5 }),
    file("package-lock.json", { added: 2 }),
    file("src/format.ts", { whitespaceOnly: true, added: 4 }),
    file("src/app.ts", { added: 30 }),
  ];
  const plan = buildReviewPlan(files, []);
  assert.equal(plan.mechanical.count, 3);
  assert.equal(plan.mechanical.added, 16);
  assert.equal(plan.mechanical.deleted, 5);
  assert.deepEqual(plan.mechanical.breakdown, [
    { label: "Dependency lockfile", count: 2 },
    { label: "Whitespace only", count: 1 },
  ]);
  assert.deepEqual(
    plan.mechanical.files.map((p) => p.file.path),
    ["package-lock.json", "src/format.ts", "yarn.lock"],
  );

  const filtered = applyFilters(plan, "", "all");
  assert.deepEqual(
    navigationFiles(filtered).map((p) => p.file.path),
    ["src/app.ts", "package-lock.json", "src/format.ts", "yarn.lock"],
  );
  assert.deepEqual(
    renderedFiles(filtered, false).map((p) => p.file.path),
    ["src/app.ts"],
  );
  assert.deepEqual(
    renderedFiles(filtered, true).map((p) => p.file.path),
    ["src/app.ts", "package-lock.json", "src/format.ts", "yarn.lock"],
  );
  // Risk planning is metadata only — no automatic approval fields exist.
  for (const p of plan.ordered) {
    assert.equal("approved" in p, false);
    assert.equal("viewed" in p, false);
  }
});

test("path filter is ordered, case-insensitive, segment-prefix matched", () => {
  assert.equal(matchesPathQuery("src/frontend/Foo.tsx", "frontend foo"), true);
  assert.equal(matchesPathQuery("src/frontend/Foo.tsx", "SRC foo"), true);
  assert.equal(matchesPathQuery("src/frontend/Foo.tsx", "foo frontend"), false);
  assert.equal(matchesPathQuery("src/backend/foo.go", "src back"), true);
  assert.equal(matchesPathQuery("src/frontend/Foo.tsx", "ront"), false);
  assert.equal(matchesPathQuery("anything.ts", "   "), true);

  const files = [
    file("src/frontend/Foo.tsx", { added: 2 }),
    file("src/backend/foo.go", { added: 2 }),
    file("package-lock.json", { added: 20 }),
  ];
  const plan = buildReviewPlan(files, [finding("src/backend/foo.go", "major")]);
  const filtered = applyFilters(plan, "foo", "all");
  assert.equal(filtered.counts.all, 2);
  assert.equal(filtered.nonMechanical.length, 2);
  assert.equal(filtered.nonMechanical[0].file.path, "src/backend/foo.go");
  assert.equal(filtered.mechanical, null);

  // Counts are computed before the risk bucket so chips stay informative.
  const lock = applyFilters(buildReviewPlan(files, []), "package", "high");
  assert.equal(lock.counts.all, 1);
  assert.equal(lock.counts.mechanical, 1);
  assert.equal(lock.nonMechanical.length, 0);
  assert.equal(lock.mechanical, null);

  const mechanicalOnly = applyFilters(buildReviewPlan(files, []), "package", "mechanical");
  assert.equal(mechanicalOnly.mechanical?.count, 1);
});

test("risk assessment explains its reasons without claiming proof", () => {
  const low = assessRisk(file("src/plain.ts"));
  assert.equal(low.level, "low");
  assert.deepEqual(low.reasons, ["No specific risk signals"]);

  const minor = assessRisk(file("src/plain.ts"), [finding("src/plain.ts", "minor")]);
  assert.equal(minor.level, "medium");
  assert.match(minor.reasons.join(" "), /minor finding/);

  const critical = assessRisk(file("src/plain.ts"), [finding("src/plain.ts", "critical")]);
  assert.equal(critical.level, "high");

  const sensitive = assessRisk(file("src/auth/session.ts"));
  assert.equal(sensitive.level, "medium");
  assert.ok(sensitive.reasons.includes("Sensitive area"));

  const summary = assessRisk(
    file("src/plain.ts", {
      hunkSummaries: [{ start: 1, end: 2, severity: "high", text: "Check" }],
    }),
  );
  assert.equal(summary.level, "medium");
  assert.ok(summary.reasons.some((r) => /high-attention hunk/.test(r)));

  const big = assessRisk(file("src/plain.ts", { added: 301 }));
  assert.equal(big.level, "medium");
  assert.ok(big.reasons.some((r) => /Large change/.test(r)));
});

test("sensitive path detection avoids substring false positives", () => {
  assert.equal(sensitivePath("src/auth/session.ts"), true);
  assert.equal(sensitivePath(".github/workflows/ci.yml"), true);
  assert.equal(sensitivePath("deploy/Dockerfile"), true);
  assert.equal(sensitivePath("db/migrations/001.sql"), true);
  assert.equal(sensitivePath("src/author.ts"), false);
  assert.equal(sensitivePath("README.md"), false);
});
