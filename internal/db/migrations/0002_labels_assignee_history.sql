CREATE TABLE labels (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    project_id  INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name        TEXT NOT NULL,             -- Trimmed, lowercase
    colour      TEXT NOT NULL,             -- "#d73a4a"
    description TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL,
    UNIQUE (project_id, name)
);

-- GitHub's default labels, for every project. The same list is in labels.go,
-- for new projects.
WITH defaults (name, colour, description) AS (VALUES
    ('accessibility',    '#f143ab', 'Barrier affecting people with disabilities'),
    ('bug',              '#d73a4a', 'Something isn''t working'),
    ('documentation',    '#0075ca', 'Improvements or additions to documentation'),
    ('duplicate',        '#cfd3d7', 'This issue or pull request already exists'),
    ('enhancement',      '#a2eeef', 'New feature or request'),
    ('good first issue', '#7057ff', 'Good for newcomers'),
    ('help wanted',      '#008672', 'Extra attention is needed'),
    ('invalid',          '#e4e669', 'This doesn''t seem right'),
    ('question',         '#d876e3', 'Further information is requested'),
    ('wontfix',          '#ffffff', 'This will not be worked on')
)
INSERT INTO labels (project_id, name, colour, description, created_at)
SELECT p.id, d.name, d.colour, d.description, strftime('%Y-%m-%dT%H:%M:%SZ', 'now')
FROM projects p CROSS JOIN defaults d
ORDER BY p.id, d.name;

-- Labels in use that aren't defaults get a neutral grey.
INSERT INTO labels (project_id, name, colour, created_at)
SELECT DISTINCT i.project_id, il.label, '#ededed', strftime('%Y-%m-%dT%H:%M:%SZ', 'now')
FROM issue_labels il JOIN issues i ON i.id = il.issue_id
WHERE NOT EXISTS (SELECT 1 FROM labels l WHERE l.project_id = i.project_id AND l.name = il.label)
ORDER BY i.project_id, il.label;

-- No table refers to issue_labels, so dropping it deletes nothing else.
CREATE TABLE new_issue_labels (
    issue_id    INTEGER NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
    label_id    INTEGER NOT NULL REFERENCES labels(id) ON DELETE CASCADE,
    PRIMARY KEY (issue_id, label_id)
) WITHOUT ROWID;
INSERT INTO new_issue_labels (issue_id, label_id)
SELECT il.issue_id, l.id
FROM issue_labels il
JOIN issues i ON i.id = il.issue_id
JOIN labels l ON l.project_id = i.project_id AND l.name = il.label;
DROP TABLE issue_labels;
ALTER TABLE new_issue_labels RENAME TO issue_labels;
CREATE INDEX idx_issue_labels_label ON issue_labels(label_id);

ALTER TABLE issues ADD COLUMN assignee TEXT NOT NULL DEFAULT ''
    CHECK (assignee IN ('', 'human', 'agent'));
ALTER TABLE issues ADD COLUMN assignee_name TEXT NOT NULL DEFAULT ''; -- Not used yet
ALTER TABLE issues ADD COLUMN handed_over INTEGER NOT NULL DEFAULT 0; -- 1 after the user assigned the issue to an agent, until one answers

ALTER TABLE comments ADD COLUMN edited_at TEXT NOT NULL DEFAULT ''; -- Empty if never edited

CREATE TABLE issue_events (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    issue_id    INTEGER NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
    author      TEXT NOT NULL CHECK (author IN ('human', 'agent')),
    agent_name  TEXT NOT NULL DEFAULT '',
    kind        TEXT NOT NULL CHECK (kind IN ('status', 'title', 'assignee', 'label_added', 'label_removed')),
    old         TEXT NOT NULL DEFAULT '',
    new         TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL
);
CREATE INDEX idx_issue_events_issue ON issue_events(issue_id, id);
