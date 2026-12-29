CREATE TABLE projects (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    slug        TEXT NOT NULL UNIQUE,
    name        TEXT NOT NULL,
    repo_tag    TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL
);

CREATE TABLE issues (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    project_id  INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    author      TEXT NOT NULL CHECK (author IN ('human', 'agent')),
    agent_name  TEXT NOT NULL DEFAULT '', -- Optional, e.g. "claude" or "codex"
    title       TEXT NOT NULL,
    status      TEXT NOT NULL DEFAULT 'open'
                CHECK (status IN ('open', 'in_progress', 'review', 'closed')),
    repo_ref    TEXT NOT NULL DEFAULT '',
    body        TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL            -- Also updated by new comments and attachments
);

CREATE TABLE issue_labels (
    issue_id    INTEGER NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
    label       TEXT NOT NULL,           -- Trimmed, lowercase
    PRIMARY KEY (issue_id, label)
) WITHOUT ROWID;

CREATE TABLE comments (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    issue_id    INTEGER NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
    author      TEXT NOT NULL CHECK (author IN ('human', 'agent')),
    agent_name  TEXT NOT NULL DEFAULT '',
    kind        TEXT NOT NULL DEFAULT 'note'
                CHECK (kind IN ('note', 'review_request', 'feedback')),
    body        TEXT NOT NULL,
    verdict     TEXT NOT NULL DEFAULT ''
                CHECK (verdict IN ('', 'green', 'amber', 'red')),
    review_id   INTEGER REFERENCES comments(id) ON DELETE CASCADE, -- The review a verdict answers
    created_at  TEXT NOT NULL,
    CHECK ((verdict = '') = (review_id IS NULL))
);

CREATE TABLE checklist_items (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    comment_id  INTEGER NOT NULL REFERENCES comments(id) ON DELETE CASCADE, -- The review request
    position    INTEGER NOT NULL,        -- 1, 2, 3...
    text        TEXT NOT NULL,
    sets        TEXT NOT NULL DEFAULT '[]', -- JSON array of set names to show beside the item
    mark        TEXT NOT NULL DEFAULT '' CHECK (mark IN ('', 'pass', 'fail')),
    note        TEXT NOT NULL DEFAULT '',
    UNIQUE (comment_id, position)
);

CREATE TABLE attachments (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    issue_id    INTEGER NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
    comment_id  INTEGER REFERENCES comments(id) ON DELETE CASCADE,
    set_name    TEXT NOT NULL DEFAULT '', -- Groups versions to compare, e.g. "strikes C4"
    version     TEXT NOT NULL DEFAULT '', -- Label within the set, e.g. "before", "new", "real piano"
    filename    TEXT NOT NULL,            -- Original name, for display only
    ext         TEXT NOT NULL,            -- Lowercase, including dot
    mime_type   TEXT NOT NULL,
    size_bytes  INTEGER NOT NULL,
    draft       INTEGER NOT NULL DEFAULT 0, -- 1 until the comment it belongs to is posted
    created_at  TEXT NOT NULL,
    CHECK ((set_name = '') = (version = ''))
);

CREATE UNIQUE INDEX idx_attachments_version ON attachments(comment_id, set_name, version)
    WHERE set_name <> '';
CREATE INDEX idx_issues_project_status ON issues(project_id, status);
CREATE INDEX idx_issue_labels_label ON issue_labels(label);
CREATE INDEX idx_comments_issue ON comments(issue_id, id);
CREATE INDEX idx_attachments_issue ON attachments(issue_id);
