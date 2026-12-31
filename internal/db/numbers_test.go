package db

import (
	"errors"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"
)

func TestIssueNumbers(t *testing.T) {
	d, _ := openTest(t)
	ctx := t.Context()
	p, q := addProject(t, d, "p"), addProject(t, d, "q")
	add := func(projectID, want int64) Issue {
		t.Helper()
		i := addIssue(t, d, projectID, "x")
		if i.Number != want {
			t.Errorf("issue %d of project %d has the number %d, want %d", i.ID, projectID, i.Number, want)
		}
		return i
	}
	remove := func(i Issue) {
		t.Helper()
		if err := d.DeleteIssue(ctx, i.ID); err != nil {
			t.Fatal(err)
		}
	}
	p1, q1 := add(p.ID, 1), add(q.ID, 1)
	p2, p3 := add(p.ID, 2), add(p.ID, 3)
	q2 := add(q.ID, 2)
	for _, want := range []Issue{p1, p2, p3, q1, q2} {
		if got := must[Issue](t)(d.GetIssueByNumber(ctx, want.ProjectID, want.Number)); got.ID != want.ID || got.Number != want.Number {
			t.Errorf("found %+v, want %+v", got, want)
		}
	}
	for _, c := range [][2]int64{{q.ID, 3}, {p.ID, 0}, {p.ID, -1}, {99, 1}} {
		if _, err := d.GetIssueByNumber(ctx, c[0], c[1]); !errors.Is(err, ErrNotFound) {
			t.Errorf("number %d in project %d: %v, want ErrNotFound", c[1], c[0], err)
		}
	}

	// A number is never used twice, even if no issue is left.
	remove(p3)
	p4 := add(p.ID, 4)
	remove(p2)
	remove(p4)
	remove(p1)
	add(p.ID, 5)
	add(q.ID, 3)

	// An issue that wasn't created takes no number.
	if _, err := d.CreateIssue(ctx, NewIssue{ProjectID: p.ID, Author: AuthorHuman, Title: "x", Labels: []string{"none"}}); !errors.Is(err, ErrUnknownLabel) {
		t.Errorf("got %v, want ErrUnknownLabel", err)
	}
	add(p.ID, 6)
}

func TestIssueNumbersTogether(t *testing.T) {
	d, _ := openTest(t)
	p := addProject(t, d, "p")
	const n = 20
	var wg sync.WaitGroup
	for range n {
		wg.Go(func() {
			if _, err := d.CreateIssue(t.Context(), NewIssue{ProjectID: p.ID, Author: AuthorHuman, Title: "x"}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	for number := range int64(n) {
		must[Issue](t)(d.GetIssueByNumber(t.Context(), p.ID, number+1))
	}
}

func TestTextsWith(t *testing.T) {
	d, _ := openTest(t)
	p, q := addProject(t, d, "p"), addProject(t, d, "q")
	add := func(projectID int64, body, comment string) int64 {
		i := must[Issue](t)(d.CreateIssue(t.Context(), NewIssue{ProjectID: projectID, Author: AuthorHuman, Title: "x", Body: body}))
		addComment(t, d, NewComment{IssueID: i.ID, Author: AuthorHuman, Body: comment})
		return i.ID
	}
	target := add(p.ID, "#1", "#1")
	inBody, inComment := add(p.ID, "a #1", "no"), add(p.ID, "no", "b #1")
	add(q.ID, "#1", "#1")
	add(q.ID, "#1", "#1")
	got := must[[]Text](t)(d.TextsWith(t.Context(), p.ID, "#1", target))
	if want := []Text{{inBody, "a #1"}, {inComment, "b #1"}}; !slices.Equal(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestUpgradeNumbersIssues(t *testing.T) {
	captureLog(t)
	path := filepath.Join(t.TempDir(), "board.db")
	released := migrations
	useMigrations(t, migration1, migration2)
	old := openAt(t, path, time.Now)
	// The ids are mixed between the projects, and some were deleted.
	if _, err := old.pool.Exec(`
		INSERT INTO projects (id, slug, name, created_at) VALUES
			(1, 'audio', 'Audio', '2026-12-01T10:00:00Z'), (3, 'core', 'Core', '2026-12-01T10:00:00Z'), (4, 'empty', 'Empty', '2026-12-01T10:00:00Z');
		INSERT INTO issues (id, project_id, author, title, created_at, updated_at)
		SELECT value ->> 0, value ->> 1, 'human', 'x', '2026-12-04T10:00:00Z', '2026-12-04T10:00:00Z'
		FROM json_each('[[2,3],[3,1],[5,1],[8,3],[9,1],[20,3],[21,3],[30,1]]');
		DELETE FROM issues WHERE id = 30;`); err != nil {
		t.Fatal(err)
	}

	migrations = released
	d := openAt(t, path, time.Now)
	if v := userVersion(t, d); v != len(migrations) {
		t.Errorf("version = %d, want %d", v, len(migrations))
	}
	const all = `SELECT json_array(id, project_id, number) FROM issues ORDER BY id`
	want := []string{"[2,3,1]", "[3,1,1]", "[5,1,2]", "[8,3,2]", "[9,1,3]", "[20,3,3]", "[21,3,4]"}
	if got := rows(t, d, all); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := rows(t, d, `SELECT next_issue_number FROM projects ORDER BY id`); !slices.Equal(got, []string{"4", "5", "1"}) {
		t.Errorf("next numbers %q", got)
	}
	for _, c := range []struct{ project, id, number int64 }{{1, 22, 4}, {3, 23, 5}, {4, 24, 1}, {1, 25, 5}} {
		if i := addIssue(t, d, c.project, "new"); i.ID != c.id || i.Number != c.number {
			t.Errorf("project %d: new issue %d has the number %d, want %d and %d", c.project, i.ID, i.Number, c.id, c.number)
		}
	}
	if _, err := d.pool.Exec(`UPDATE issues SET number = 1 WHERE id = 5`); err == nil {
		t.Error("two issues of a project can have the same number")
	}
}
