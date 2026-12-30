#!/usr/bin/env node
// Dev-only wrapper: `npm run review -- <path>` registers a repo with the
// running gitlayers server (the same POST /api/projects a CLI join uses,
// so it is idempotent per repo spelling) and opens the project overview in
// the vite dev server. The production binary never ships this file: it is
// referenced only from package.json scripts and is not part of the vite
// build.
//
// The server is NOT started for you: if nothing answers at the API address,
// the wrapper fails with the command that fixes it. GITLAYERS_ADDR selects
// the backend exactly like the vite proxy does (and the vite port is
// derived from it the same way: prod port minus one). Set
// GITLAYERS_NO_OPEN=1 to print the URL instead of opening a browser.
import fs from "node:fs";
import path from "node:path";
import { spawnSync } from "node:child_process";

function apiOrigin() {
  const raw = process.env.GITLAYERS_ADDR ?? "http://127.0.0.1:55492";
  return raw.startsWith("http://") || raw.startsWith("https://")
    ? raw.replace(/\/+$/, "")
    : `http://${raw}`;
}

// Mirrors devPortFor() in vite.config.ts so the wrapper opens the same
// dev server `npm run dev` is running.
function devOrigin() {
  const m = apiOrigin().match(/:(\d+)(?:\/|$)/);
  const prod = m ? parseInt(m[1], 10) : 55492;
  return `http://127.0.0.1:${prod - 1}`;
}

function fail(message) {
  console.error(`gitlayers review: ${message}`);
  process.exit(1);
}

const arg = process.argv[2];
if (!arg || arg === "--help" || arg === "-h") {
  console.error("usage: npm run review -- <repo-path>");
  process.exit(arg ? 0 : 1);
}

// path.resolve mirrors the CLI/store id derivation (filepath.Abs): no
// symlink evaluation, so registering the same path a CLI join would use
// lands on the same project id instead of a duplicate row.
const repoPath = path.resolve(arg);
let stat;
try {
  stat = fs.statSync(repoPath);
} catch {
  fail(`no such directory: ${repoPath}`);
}
if (!stat.isDirectory()) {
  fail(`not a directory: ${repoPath}`);
}

const api = apiOrigin();
let res;
try {
  res = await fetch(`${api}/api/projects`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ repoPath }),
    signal: AbortSignal.timeout(5000),
  });
} catch (err) {
  fail(
    `no gitlayers server answering at ${api} — start one first: gitlayers ${repoPath}`,
  );
}
if (!res.ok) {
  const body = await res.text();
  fail(`server rejected ${repoPath}: HTTP ${res.status} ${body}`);
}
const project = await res.json();
const url = `${devOrigin()}/#/project/${project.id}/overview`;
console.log(`registered ${repoPath} (project ${project.id})`);

if (process.env.GITLAYERS_NO_OPEN === "1") {
  console.log(`open ${url}`);
} else {
  const opener = process.platform === "darwin" ? "open" : "xdg-open";
  const opened = spawnSync(opener, [url], { stdio: "ignore" });
  if (opened.error) {
    console.log(`open ${url}`);
  } else {
    console.log(`opened ${url}`);
  }
}
