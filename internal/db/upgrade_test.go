package db

import (
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// version1 is a board as the first version of the program left it: projects that
// share label names, labels that are defaults now, odd label names, and issues in
// every place of the inbox.
const version1 = `
INSERT INTO projects (id, slug, name, repo_tag, created_at) VALUES
	(1, 'audio', '오디오', 'engine', '2026-12-01T10:00:00Z'),
	(3, 'core', 'Core', '', '2026-12-02T10:00:00Z'),
	(4, 'empty', 'Empty', '', '2026-12-03T10:00:00Z');
INSERT INTO issues (id, project_id, author, agent_name, title, status, repo_ref, body, created_at, updated_at) VALUES
	(1, 1, 'human', '', 'New from the user', 'open', '', 'See #2', '2026-12-04T10:00:00Z', '2026-12-04T10:00:00Z'),
	(2, 1, 'agent', 'claude', '피아노 울림', 'review', 'engine@main', 'Body', '2026-12-04T10:00:00Z', '2026-12-05T10:00:00Z'),
	(3, 1, 'agent', 'codex', 'Approved', 'closed', '', '', '2026-12-04T10:00:00Z', '2026-12-06T10:00:00Z'),
	(5, 3, 'human', '', 'Closed early', 'closed', '', '', '2026-12-04T10:00:00Z', '2026-12-04T10:00:00Z'),
	(6, 3, 'agent', '', 'Changes requested', 'in_progress', '', '', '2026-12-04T10:00:00Z', '2026-12-07T10:00:00Z'),
	(7, 3, 'human', '', 'Answered', 'open', '', '', '2026-12-04T10:00:00Z', '2026-12-08T10:00:00Z');
INSERT INTO issue_labels (issue_id, label) VALUES
	(1, 'bug'), (1, 'ui'), (2, 'dsp'), (2, 'bug'), (2, '음향'), (3, 'dsp'),
	(5, 'ui'), (6, 'bug'), (6, 'a'']" , [b'), (7, 'ui'), (7, 'good first issue');
INSERT INTO comments (id, issue_id, author, agent_name, kind, body, verdict, review_id, created_at) VALUES
	(1, 2, 'human', '', 'note', 'Why?', '', NULL, '2026-12-04T11:00:00Z'),
	(2, 2, 'agent', 'claude', 'review_request', 'Listen', '', NULL, '2026-12-05T10:00:00Z'),
	(3, 3, 'agent', 'codex', 'review_request', 'Look', '', NULL, '2026-12-05T10:00:00Z'),
	(4, 3, 'human', '', 'feedback', '', 'green', 3, '2026-12-06T10:00:00Z'),
	(6, 6, 'agent', '', 'review_request', 'Look', '', NULL, '2026-12-05T10:00:00Z'),
	(7, 6, 'human', '', 'feedback', 'No', 'red', 6, '2026-12-07T10:00:00Z'),
	(8, 7, 'agent', 'claude', 'note', 'Done', '', NULL, '2026-12-08T10:00:00Z');
INSERT INTO checklist_items (id, comment_id, position, text, sets, mark, note) VALUES
	(1, 2, 1, 'One sound', '["C4"]', '', ''), (2, 6, 1, 'Fast', '[]', 'fail', 'Slow'), (3, 6, 2, 'Small', '[]', 'pass', '');
INSERT INTO attachments (id, issue_id, comment_id, set_name, version, filename, ext, mime_type, size_bytes, draft, created_at) VALUES
	(1, 1, NULL, '', '', 'shot.png', '.png', 'image/png', 10, 0, '2026-12-04T10:00:00Z'),
	(2, 2, 2, 'C4', 'before', 'a.wav', '.wav', 'audio/wav', 11, 0, '2026-12-05T10:00:00Z'),
	(3, 2, 2, 'C4', 'new', 'b.wav', '.wav', 'audio/wav', 12, 0, '2026-12-05T10:00:00Z'),
	(9, 6, NULL, '', '', 'draft.png', '.png', 'image/png', 13, 1, '2026-12-07T10:00:00Z');`

// rows returns the result of a query as text, one line for each row.
func rows(t *testing.T, d *DB, query string) []string {
	t.Helper()
	r, err := d.pool.QueryContext(t.Context(), query)
	list, err := collect(r, err, func(r row) (s string, err error) {
		err = r.Scan(&s)
		return s, err
	})
	if err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return list
}

func TestUpgradeFromVersion1(t *testing.T) {
	captureLog(t)
	path := filepath.Join(t.TempDir(), "board.db")
	released := migrations
	useMigrations(t, migration1)
	old := openAt(t, path, time.Now)
	if _, err := old.pool.Exec(version1); err != nil {
		t.Fatal(err)
	}
	queries := []string{
		`SELECT json_array(id, slug, name, repo_tag, created_at) FROM projects ORDER BY id`,
		`SELECT json_array(id, project_id, author, agent_name, title, status, repo_ref, body, created_at, updated_at) FROM issues ORDER BY id`,
		`SELECT json_array(id, issue_id, author, agent_name, kind, body, verdict, review_id, created_at) FROM comments ORDER BY id`,
		`SELECT json_array(id, comment_id, position, text, sets, mark, note) FROM checklist_items ORDER BY id`,
		`SELECT json_array(id, issue_id, comment_id, set_name, version, filename, ext, mime_type, size_bytes, draft, created_at) FROM attachments ORDER BY id`,
		`SELECT json_array(name, seq) FROM sqlite_sequence WHERE name NOT IN ('labels', 'issue_events') ORDER BY name`, // Ids are never used twice.
	}
	before := [][]string{}
	for _, q := range queries {
		before = append(before, rows(t, old, q))
	}
	labels := rows(t, old, `SELECT json_array(issue_id, label) FROM issue_labels ORDER BY issue_id, label`)
	// The rule of version 1.
	inbox := rows(t, old, `SELECT i.id FROM issues i
		LEFT JOIN comments last ON last.id = (SELECT MAX(id) FROM comments WHERE issue_id = i.id)
		WHERE COALESCE(last.author = 'human', i.author = 'human' AND i.status <> 'closed') ORDER BY i.id`)
	if want := []string{"1", "3", "6"}; !slices.Equal(inbox, want) || len(labels) != 11 {
		t.Fatalf("the old board has the inbox %q and %d labels", inbox, len(labels))
	}

	migrations = released
	d := openAt(t, path, time.Now)
	for i, q := range queries {
		if got := rows(t, d, q); !slices.Equal(got, before[i]) {
			t.Errorf("%s:\n got %q\nwant %q", q, got, before[i])
		}
	}
	if got := rows(t, d, `SELECT json_array(il.issue_id, l.name) FROM issue_labels il JOIN labels l ON l.id = il.label_id
		ORDER BY il.issue_id, l.name`); !slices.Equal(got, labels) {
		t.Errorf("labels:\n got %q\nwant %q", got, labels)
	}
	if got := rows(t, d, `SELECT i.id FROM issue_labels il JOIN labels l ON l.id = il.label_id JOIN issues i ON i.id = il.issue_id
		WHERE l.project_id <> i.project_id`); len(got) != 0 {
		t.Errorf("issues with a label of another project: %q", got)
	}
	if got := rows(t, d, `SELECT "table" || ' ' || rowid FROM pragma_foreign_key_check`); len(got) != 0 {
		t.Errorf("broken references: %q", got)
	}
	if got := rows(t, d, `SELECT integrity_check FROM pragma_integrity_check`); !slices.Equal(got, []string{"ok"}) {
		t.Errorf("integrity check: %q", got)
	}
	ids := listIDs(t, d, IssueFilter{Inbox: true})
	slices.Sort(ids)
	if !slices.Equal(ids, []int64{1, 3, 6}) {
		t.Errorf("inbox %v, want 1, 3 and 6", ids)
	}

	// Every project has the 10 defaults seeded by migration 2, plus grey labels for any others in use.
	v2Defaults := []IssueLabel{
		{Name: "accessibility", Colour: "#f143ab", Description: "Barrier affecting people with disabilities"},
		{Name: "bug", Colour: "#d73a4a", Description: "Something isn't working"},
		{Name: "documentation", Colour: "#0075ca", Description: "Improvements or additions to documentation"},
		{Name: "duplicate", Colour: "#cfd3d7", Description: "This issue or pull request already exists"},
		{Name: "enhancement", Colour: "#a2eeef", Description: "New feature or request"},
		{Name: "good first issue", Colour: "#7057ff", Description: "Good for newcomers"},
		{Name: "help wanted", Colour: "#008672", Description: "Extra attention is needed"},
		{Name: "invalid", Colour: "#e4e669", Description: "This doesn't seem right"},
		{Name: "question", Colour: "#d876e3", Description: "Further information is requested"},
		{Name: "wontfix", Colour: "#ffffff", Description: "This will not be worked on"},
	}
	for project, others := range map[int64][]string{1: {"dsp", "ui", "음향"}, 3: {`a']" , [b`, "ui"}, 4: nil} {
		want := slices.Clone(v2Defaults)
		for _, name := range others {
			want = append(want, IssueLabel{Name: name, Colour: "#ededed"})
		}
		slices.SortFunc(want, func(a, b IssueLabel) int { return strings.Compare(a.Name, b.Name) })
		got := []IssueLabel{}
		for _, l := range must[[]Label](t)(d.ListLabels(t.Context(), project)) {
			got = append(got, l.IssueLabel)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("project %d has the labels\n%+v, want\n%+v", project, got, want)
		}
	}
	for _, i := range must[[]IssueSummary](t)(d.ListIssues(t.Context(), IssueFilter{})) {
		if i.Assignee != "" || len(must[[]IssueEvent](t)(d.ListIssueEvents(t.Context(), i.ID))) != 0 {
			t.Errorf("issue %d has an assignee or a history: %+v", i.ID, i)
		}
	}
	if c := must[Comment](t)(d.GetComment(t.Context(), 1)); !c.EditedAt.IsZero() {
		t.Errorf("a comment counts as edited: %+v", c)
	}
}
