-- Review canvas: human hunk decisions, hunk questions/answers, and
-- feedback test evidence + verification.

CREATE TABLE hunk_decisions (
  session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
  hunk_id    TEXT NOT NULL,
  decision   TEXT NOT NULL CHECK (decision IN ('approve','reject')),
  comment_id TEXT REFERENCES comments(id) ON DELETE SET NULL,
  created_at INTEGER NOT NULL DEFAULT (unixepoch()),
  updated_at INTEGER NOT NULL DEFAULT (unixepoch()),
  PRIMARY KEY (session_id, hunk_id)
);
CREATE INDEX idx_hunk_decisions_session ON hunk_decisions(session_id);

-- Hunk questions ride the existing explanation request/explanation rows:
-- the request carries the reviewer's question + hunk anchor; the answer
-- carries the hunk and the request it answers.
ALTER TABLE explanation_requests ADD COLUMN hunk_id TEXT NOT NULL DEFAULT '';
ALTER TABLE explanation_requests ADD COLUMN question TEXT NOT NULL DEFAULT '';
ALTER TABLE explanations ADD COLUMN hunk_id TEXT NOT NULL DEFAULT '';
ALTER TABLE explanations ADD COLUMN request_id TEXT NOT NULL DEFAULT '';
CREATE INDEX idx_explanation_requests_hunk ON explanation_requests(session_id, hunk_id);

-- Feedback closing/verification: agent apply note + test evidence, and the
-- reviewer's human verification verdict.
ALTER TABLE comments ADD COLUMN applied_at INTEGER;
ALTER TABLE comments ADD COLUMN applied_note TEXT NOT NULL DEFAULT '';
ALTER TABLE comments ADD COLUMN test_evidence TEXT NOT NULL DEFAULT '';
ALTER TABLE comments ADD COLUMN verification TEXT NOT NULL DEFAULT '';
ALTER TABLE comments ADD COLUMN verification_note TEXT NOT NULL DEFAULT '';
ALTER TABLE comments ADD COLUMN verified_at INTEGER;
