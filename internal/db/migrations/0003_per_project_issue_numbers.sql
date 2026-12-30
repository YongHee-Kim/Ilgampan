-- The next number to give out, so that a deleted issue's number isn't used again.
ALTER TABLE projects ADD COLUMN next_issue_number INTEGER NOT NULL DEFAULT 1;
ALTER TABLE issues ADD COLUMN number INTEGER NOT NULL DEFAULT 0; -- 1, 2, 3... in each project

UPDATE issues SET number = (
    SELECT COUNT(*) FROM issues other
    WHERE other.project_id = issues.project_id AND other.id <= issues.id
);

UPDATE projects SET next_issue_number = COALESCE(
    (SELECT MAX(number) + 1 FROM issues WHERE issues.project_id = projects.id),
    1
);

CREATE UNIQUE INDEX idx_issues_project_number ON issues(project_id, number);
