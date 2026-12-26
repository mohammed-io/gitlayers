-- Hunk questions answered by forking a review pass's ACP session.
--
-- pass_acp_sessions: the ACP session each pipeline pass ran in, keyed by the
-- reviewed diff (layergen.HashDiff) so a review session finds its describe
-- session without a run linkage. Latest pass run wins (upsert).
--
-- hunk_question_answers: outcome of the server-side answer for one
-- explanation request: whether the answer came from a fork and the error
-- message when the answer failed. The answer text itself lives in
-- explanations (linked by request_id) through the existing answer path.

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
