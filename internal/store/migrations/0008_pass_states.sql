-- Per-pass lifecycle state machine (not_started -> starting -> completed |
-- failed; failed/completed -> starting on retry). One row per (run, pass),
-- written by the run manager. The timestamp columns hold Unix MILLISECONDS
-- (not the package's usual seconds): the heartbeat is written every 2s and
-- judged against a 15s staleness window, so second precision is too coarse.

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
