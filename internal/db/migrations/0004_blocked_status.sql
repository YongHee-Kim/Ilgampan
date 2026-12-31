-- Allow the 'blocked' status on issues.
-- Foreign keys are disabled on the migration connection outside the transaction
-- and verified with PRAGMA foreign_key_check before commit.
CREATE TABLE new_issues (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    project_id    INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    number        INTEGER NOT NULL DEFAULT 0,
    author        TEXT NOT NULL CHECK (author IN ('human', 'agent')),
    agent_name    TEXT NOT NULL DEFAULT '',
    title         TEXT NOT NULL,
    status        TEXT NOT NULL DEFAULT 'open'
                  CHECK (status IN ('open', 'in_progress', 'blocked', 'review', 'closed')),
    assignee      TEXT NOT NULL DEFAULT ''
                  CHECK (assignee IN ('', 'human', 'agent')),
    assignee_name TEXT NOT NULL DEFAULT '',
    handed_over   INTEGER NOT NULL DEFAULT 0,
    repo_ref      TEXT NOT NULL DEFAULT '',
    body          TEXT NOT NULL DEFAULT '',
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL
);

INSERT INTO new_issues (
    id, project_id, number, author, agent_name, title, status,
    assignee, assignee_name, handed_over, repo_ref, body, created_at, updated_at
)
SELECT
    id, project_id, number, author, agent_name, title, status,
    assignee, assignee_name, handed_over, repo_ref, body, created_at, updated_at
FROM issues;

DROP TABLE issues;
ALTER TABLE new_issues RENAME TO issues;

CREATE INDEX idx_issues_project_status ON issues(project_id, status);
CREATE UNIQUE INDEX idx_issues_project_number ON issues(project_id, number);
