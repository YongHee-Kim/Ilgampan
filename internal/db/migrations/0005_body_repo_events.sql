-- Allow 'body' and 'repo_ref' kinds in issue_events so description and ref edits
-- appear in the issue timeline.
-- Foreign keys are disabled on the migration connection outside the transaction
-- and verified with PRAGMA foreign_key_check before commit.
CREATE TABLE new_issue_events (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    issue_id    INTEGER NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
    author      TEXT NOT NULL CHECK (author IN ('human', 'agent')),
    agent_name  TEXT NOT NULL DEFAULT '',
    kind        TEXT NOT NULL CHECK (kind IN ('status', 'title', 'assignee', 'label_added', 'label_removed', 'body', 'repo_ref')),
    old         TEXT NOT NULL DEFAULT '',
    new         TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL
);

INSERT INTO new_issue_events (id, issue_id, author, agent_name, kind, old, new, created_at)
SELECT id, issue_id, author, agent_name, kind, old, new, created_at
FROM issue_events;

DROP TABLE issue_events;
ALTER TABLE new_issue_events RENAME TO issue_events;

CREATE INDEX idx_issue_events_issue ON issue_events(issue_id, id);
