-- Saved batches of the model steps.
--
-- Every model step (layers, describe, security, review, diagrams) works in
-- batches: one harness call per batch. A batch's outcome is written here as
-- soon as it finishes, so a restart, a stop or a partial failure keeps every
-- batch that succeeded. batch_key is a hash of the batch's content, the
-- prompt version and the model, so a batch is reused only when all three are
-- unchanged. result is the validated JSON the step merges; error is set on a
-- failed batch.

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
