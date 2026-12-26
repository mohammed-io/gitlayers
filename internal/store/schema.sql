-- letsreview schema: the final schema of the former migrations 0001-0011,
-- applied by the 0001_init migration. Generated from sqlite_master.
CREATE TABLE branches (
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  project_id   TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  name         TEXT NOT NULL,
  created_at   INTEGER NOT NULL DEFAULT (unixepoch()),
  last_seen_at INTEGER NOT NULL DEFAULT (unixepoch()),
  UNIQUE (project_id, name)
);

CREATE TABLE pipeline_runs (
  id            INTEGER PRIMARY KEY AUTOINCREMENT,
  run_id        TEXT NOT NULL UNIQUE,      -- 8-byte hex from layergen RunSnapshot
  project_id    TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  branch_id     INTEGER NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
  state         TEXT NOT NULL DEFAULT 'running'
                CHECK (state IN ('running','ready','errored','successful')),
  error_message TEXT NOT NULL DEFAULT '',
  raw_output    TEXT NOT NULL DEFAULT '',  -- bounded harness stdout capture
  pid           INTEGER NOT NULL DEFAULT 0, -- live process-group leader; 0 when terminal
  diff_hash     TEXT NOT NULL DEFAULT '',
  base_ref      TEXT NOT NULL DEFAULT '',
  passes        TEXT NOT NULL DEFAULT '[]', -- JSON []PassState
  created_at    INTEGER NOT NULL DEFAULT (unixepoch()),
  started_at    INTEGER,
  errored_at    INTEGER,
  success_at    INTEGER
, head_commit TEXT NOT NULL DEFAULT '');

CREATE TABLE sessions (
  id         TEXT PRIMARY KEY,
  project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  branch_id  INTEGER NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
  title      TEXT NOT NULL DEFAULT '',
  mode       TEXT NOT NULL DEFAULT 'working',  -- working|staged|refs
  base_ref   TEXT NOT NULL DEFAULT '',
  head_ref   TEXT NOT NULL DEFAULT '',
  diff       TEXT NOT NULL DEFAULT '',         -- raw unified diff (gitdiff Request.Raw())
  summary    TEXT NOT NULL DEFAULT '',
  stats      TEXT NOT NULL DEFAULT '{}',       -- JSON map[string]int
  meta       TEXT NOT NULL DEFAULT '{}',       -- JSON map[string]string
  created_at INTEGER NOT NULL DEFAULT (unixepoch())
);

CREATE TABLE summaries (
  id              INTEGER PRIMARY KEY AUTOINCREMENT,
  pipeline_run_id INTEGER NOT NULL REFERENCES pipeline_runs(id) ON DELETE CASCADE,
  project_id      TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  file_name       TEXT NOT NULL,
  from_line       INTEGER NOT NULL,
  to_line         INTEGER NOT NULL,
  severity        TEXT NOT NULL DEFAULT 'info'
                  CHECK (severity IN ('info','trivial','minor','major','critical')),
  text            TEXT NOT NULL,
  kind            TEXT NOT NULL DEFAULT 'hunk' CHECK (kind IN ('file','hunk','overview')),
  created_at      INTEGER NOT NULL DEFAULT (unixepoch())
);

CREATE TABLE comments (
  id              TEXT PRIMARY KEY,
  session_id      TEXT REFERENCES sessions(id) ON DELETE SET NULL,  -- history survives branch/session cleanup
  branch_id       INTEGER REFERENCES branches(id) ON DELETE SET NULL,
  branch_name     TEXT NOT NULL DEFAULT '',                          -- snapshot for history display
  pipeline_run_id INTEGER REFERENCES pipeline_runs(id) ON DELETE SET NULL,
  project_id      TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  file_name       TEXT NOT NULL,
  from_line       INTEGER NOT NULL,
  to_line         INTEGER NOT NULL,
  body            TEXT NOT NULL,
  source          TEXT NOT NULL DEFAULT 'human' CHECK (source IN ('human','agent')),
  created_at      INTEGER NOT NULL DEFAULT (unixepoch()),
  resolved        INTEGER NOT NULL DEFAULT 0,
  resolved_at     INTEGER,
  sent_at         INTEGER                                  -- set when the comment was sent to the review agent
, applied_at INTEGER, applied_note TEXT NOT NULL DEFAULT '', test_evidence TEXT NOT NULL DEFAULT '', verification TEXT NOT NULL DEFAULT '', verification_note TEXT NOT NULL DEFAULT '', verified_at INTEGER);

CREATE TABLE explanations (
  id         TEXT PRIMARY KEY,
  session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
  file_name  TEXT NOT NULL,
  from_line  INTEGER NOT NULL,
  to_line    INTEGER NOT NULL,
  body       TEXT NOT NULL,
  created_at INTEGER NOT NULL DEFAULT (unixepoch())
, hunk_id TEXT NOT NULL DEFAULT '', request_id TEXT NOT NULL DEFAULT '');

CREATE TABLE explanation_requests (
  id         TEXT PRIMARY KEY,
  session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
  file_name  TEXT NOT NULL,
  from_line  INTEGER NOT NULL,
  to_line    INTEGER NOT NULL,
  resolved   INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL DEFAULT (unixepoch())
, hunk_id TEXT NOT NULL DEFAULT '', question TEXT NOT NULL DEFAULT '');

CREATE TABLE events (
  seq        INTEGER PRIMARY KEY AUTOINCREMENT, -- global, replaces nextEventSeq
  type       TEXT NOT NULL,
  project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
  payload    TEXT NOT NULL,                     -- JSON review|explanation_request|explanation
  created_at INTEGER NOT NULL DEFAULT (unixepoch())
);

CREATE TABLE diagrams (
  id              INTEGER PRIMARY KEY AUTOINCREMENT,
  pipeline_run_id INTEGER NOT NULL REFERENCES pipeline_runs(id) ON DELETE CASCADE,
  layer_id        INTEGER NOT NULL,          -- layer id from the layers pass
  title           TEXT NOT NULL,
  sort_order      INTEGER NOT NULL DEFAULT 0,
  created_at      INTEGER NOT NULL DEFAULT (unixepoch()),
  UNIQUE (pipeline_run_id, layer_id, sort_order)
);

CREATE TABLE diagram_participants (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  diagram_id INTEGER NOT NULL REFERENCES diagrams(id) ON DELETE CASCADE,
  name       TEXT NOT NULL,
  sort_order INTEGER NOT NULL DEFAULT 0,
  UNIQUE (diagram_id, sort_order)
);

CREATE TABLE diagram_messages (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  diagram_id INTEGER NOT NULL REFERENCES diagrams(id) ON DELETE CASCADE,
  from_idx   INTEGER NOT NULL,
  to_idx     INTEGER NOT NULL,
  label      TEXT NOT NULL,
  self       INTEGER NOT NULL DEFAULT 0,
  sort_order INTEGER NOT NULL DEFAULT 0,
  CHECK (from_idx >= 0 AND to_idx >= 0),
  UNIQUE (diagram_id, sort_order)
);

CREATE TABLE meta (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL
);

CREATE TABLE pipeline_pass_logs (
  run_row_id INTEGER NOT NULL REFERENCES pipeline_runs(id) ON DELETE CASCADE,
  pass       TEXT NOT NULL,
  log        TEXT NOT NULL,
  truncated  INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL DEFAULT (unixepoch()),
  PRIMARY KEY (run_row_id, pass)
);

CREATE TABLE pipeline_artifacts (
  run_row_id INTEGER NOT NULL REFERENCES pipeline_runs(id) ON DELETE CASCADE,
  kind       TEXT NOT NULL CHECK (kind IN ('layers','findings')),
  json       TEXT NOT NULL,
  updated_at INTEGER NOT NULL DEFAULT (unixepoch()),
  PRIMARY KEY (run_row_id, kind)
);

CREATE TABLE pipeline_pass_inputs (
  run_row_id  INTEGER NOT NULL REFERENCES pipeline_runs(id) ON DELETE CASCADE,
  pass        TEXT NOT NULL,
  invocation  INTEGER NOT NULL,
  prompt      TEXT NOT NULL,
  bin         TEXT NOT NULL DEFAULT '',
  args        TEXT NOT NULL DEFAULT '[]',
  dir         TEXT NOT NULL DEFAULT '',
  created_at  INTEGER NOT NULL DEFAULT (unixepoch()),
  PRIMARY KEY (run_row_id, pass, invocation)
);

CREATE TABLE pipeline_pass_input_files (
  run_row_id  INTEGER NOT NULL REFERENCES pipeline_runs(id) ON DELETE CASCADE,
  pass        TEXT NOT NULL,
  invocation  INTEGER NOT NULL,
  name        TEXT NOT NULL,
  size        INTEGER NOT NULL,
  truncated   INTEGER NOT NULL DEFAULT 0,
  sha256      TEXT NOT NULL,
  PRIMARY KEY (run_row_id, pass, invocation, name)
);

CREATE TABLE pipeline_input_blobs (
  run_row_id  INTEGER NOT NULL REFERENCES pipeline_runs(id) ON DELETE CASCADE,
  sha256      TEXT NOT NULL,
  content     TEXT NOT NULL,
  PRIMARY KEY (run_row_id, sha256)
);

CREATE TABLE hunk_decisions (
  session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
  hunk_id    TEXT NOT NULL,
  decision   TEXT NOT NULL CHECK (decision IN ('approve','reject')),
  comment_id TEXT REFERENCES comments(id) ON DELETE SET NULL,
  created_at INTEGER NOT NULL DEFAULT (unixepoch()),
  updated_at INTEGER NOT NULL DEFAULT (unixepoch()),
  PRIMARY KEY (session_id, hunk_id)
);

CREATE TABLE pipeline_pass_states (
  run_row_id                 INTEGER NOT NULL REFERENCES pipeline_runs(id) ON DELETE CASCADE,
  pass                       TEXT    NOT NULL,
  state                      TEXT    NOT NULL
                             CHECK (state IN ('not_started','starting','completed','failed')),
  failure_reason             TEXT    NOT NULL DEFAULT ''
                             CHECK (failure_reason IN ('','error','cancelled','stalled')),
  error_message              TEXT    NOT NULL DEFAULT '',
  -- 1 on the one pass row that spent the run's automatic (watchdog) retry;
  -- at most one such row exists per run.
  auto_retried               INTEGER NOT NULL DEFAULT 0 CHECK (auto_retried IN (0,1)),
  not_started_at             INTEGER,
  starting_at                INTEGER,
  completed_at               INTEGER,
  failed_at                  INTEGER,
  last_progress_heartbeat_at INTEGER,
  PRIMARY KEY (run_row_id, pass)
);

CREATE TABLE pass_acp_sessions (
  project_id     TEXT    NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  diff_hash      TEXT    NOT NULL,
  pass           TEXT    NOT NULL,
  bin            TEXT    NOT NULL,
  model          TEXT    NOT NULL DEFAULT '',
  reasoning      TEXT    NOT NULL DEFAULT '',
  cwd            TEXT    NOT NULL,
  acp_session_id TEXT    NOT NULL,
  created_at     INTEGER NOT NULL DEFAULT (unixepoch()),
  PRIMARY KEY (project_id, diff_hash, pass)
);

CREATE TABLE hunk_question_answers (
  request_id TEXT    PRIMARY KEY,
  forked     INTEGER NOT NULL DEFAULT 0 CHECK (forked IN (0,1)),
  error      TEXT    NOT NULL DEFAULT '',
  updated_at INTEGER NOT NULL DEFAULT (unixepoch())
);

CREATE TABLE pipeline_batches (
  run_row_id INTEGER NOT NULL REFERENCES pipeline_runs(id) ON DELETE CASCADE,
  pass       TEXT    NOT NULL,
  batch_key  TEXT    NOT NULL,
  label      TEXT    NOT NULL DEFAULT '',
  status     TEXT    NOT NULL CHECK (status IN ('done','failed')),
  result     TEXT    NOT NULL DEFAULT '',
  error      TEXT    NOT NULL DEFAULT '',
  updated_at INTEGER NOT NULL DEFAULT (unixepoch()),
  PRIMARY KEY (run_row_id, pass, batch_key)
);

CREATE TABLE "projects" (
		id         TEXT PRIMARY KEY,
		path       TEXT NOT NULL,
		branch     TEXT NOT NULL DEFAULT '',
		state      TEXT NOT NULL DEFAULT 'active'
		           CHECK (state IN ('active','stale','pinned')),
		created_at INTEGER NOT NULL DEFAULT (unixepoch()),
		last_ping  INTEGER NOT NULL DEFAULT (unixepoch())
	);

CREATE INDEX idx_pipeline_runs_project ON pipeline_runs(project_id, created_at DESC);

CREATE INDEX idx_pipeline_runs_branch ON pipeline_runs(branch_id, created_at DESC);

CREATE INDEX idx_summaries_run    ON summaries(pipeline_run_id);

CREATE INDEX idx_summaries_anchor ON summaries(project_id, file_name, from_line);

CREATE INDEX idx_comments_session   ON comments(session_id, created_at);

CREATE INDEX idx_comments_unresolved ON comments(project_id, resolved) WHERE resolved = 0;

CREATE INDEX idx_comments_sent ON comments(session_id, sent_at) WHERE sent_at IS NOT NULL;

CREATE INDEX idx_events_project ON events(project_id, seq);

CREATE INDEX idx_pipeline_artifacts_project ON pipeline_artifacts(run_row_id);

CREATE INDEX idx_hunk_decisions_session ON hunk_decisions(session_id);

CREATE INDEX idx_explanation_requests_hunk ON explanation_requests(session_id, hunk_id);

CREATE UNIQUE INDEX idx_projects_path_branch ON projects(path, branch);

CREATE INDEX idx_projects_path ON projects(path);

-- GitHub inline review comments posted from a session: one row per dedup key.
CREATE TABLE IF NOT EXISTS github_comment_deliveries (
	dedup_key TEXT PRIMARY KEY,
	project_id TEXT NOT NULL,
	session_id TEXT NOT NULL,
	comment_id TEXT NOT NULL,
	repo_full_name TEXT NOT NULL,
	pr_number INTEGER NOT NULL,
	commit_id TEXT NOT NULL,
	path TEXT NOT NULL,
	side TEXT NOT NULL,
	start_line INTEGER NOT NULL DEFAULT 0,
	line INTEGER NOT NULL,
	body TEXT NOT NULL,
	status TEXT NOT NULL,
	github_comment_id TEXT NOT NULL DEFAULT '',
	html_url TEXT NOT NULL DEFAULT '',
	error TEXT NOT NULL DEFAULT '',
	attempts INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_github_deliveries_session
	ON github_comment_deliveries(session_id, comment_id);
