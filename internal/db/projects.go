package db

import "context"

const selectProjects = `
	SELECT p.id, p.slug, p.name, p.repo_tag, p.created_at,
		COUNT(*) FILTER (WHERE i.status = 'open'),
		COUNT(*) FILTER (WHERE i.status = 'in_progress'),
		COUNT(*) FILTER (WHERE i.status = 'blocked'),
		COUNT(*) FILTER (WHERE i.status = 'review'),
		COUNT(*) FILTER (WHERE i.status = 'closed')
	FROM projects p LEFT JOIN issues i ON i.project_id = p.id`

func scanProject(r row) (Project, error) {
	var p Project
	err := r.Scan(&p.ID, &p.Slug, &p.Name, &p.RepoTag, timeColumn{&p.CreatedAt},
		&p.Counts.Open, &p.Counts.InProgress, &p.Counts.Blocked, &p.Counts.Review, &p.Counts.Closed)
	return p, err
}

// ListProjects returns all projects, ordered by name.
func (r *Reader) ListProjects(ctx context.Context) ([]Project, error) {
	rows, err := r.q.QueryContext(ctx, selectProjects+`
		GROUP BY p.id ORDER BY p.name COLLATE NOCASE, p.id`)
	projects, err := collect(rows, err, scanProject)
	return projects, wrap(err, "list projects")
}

// GetProject returns a project, or [ErrNotFound].
func (r *Reader) GetProject(ctx context.Context, id int64) (Project, error) {
	p, err := scanProject(r.q.QueryRowContext(ctx, selectProjects+`
		WHERE p.id = ? GROUP BY p.id`, id))
	return p, wrap(err, "project %d", id)
}

// GetProjectBySlug returns a project, or [ErrNotFound].
func (r *Reader) GetProjectBySlug(ctx context.Context, slug string) (Project, error) {
	p, err := scanProject(r.q.QueryRowContext(ctx, selectProjects+`
		WHERE p.slug = ? GROUP BY p.id`, slug))
	return p, wrap(err, "project %q", slug)
}

// CreateProject adds a project with the default labels. It returns [ErrConflict] if the slug is in use.
func (w *Writer) CreateProject(ctx context.Context, n NewProject) (Project, error) {
	var p Project
	err := w.atomic(ctx, func(w *Writer) error {
		id, err := scanID(w.q.QueryRowContext(ctx, `
			INSERT INTO projects (slug, name, repo_tag, created_at)
			VALUES (?, ?, ?, ?) RETURNING id`,
			n.Slug, n.Name, n.RepoTag, formatTime(w.now())))
		if err != nil {
			return wrap(err, "create project %q", n.Slug)
		}
		for _, l := range defaultLabels {
			if _, err := w.CreateLabel(ctx, id, l); err != nil {
				return err
			}
		}
		p, err = w.GetProject(ctx, id)
		return err
	})
	return p, err
}

// UpdateProject changes the fields set in u and returns the result, or
// [ErrNotFound].
func (w *Writer) UpdateProject(ctx context.Context, id int64, u ProjectUpdate) (Project, error) {
	var p Project
	err := w.atomic(ctx, func(w *Writer) error {
		res, err := w.q.ExecContext(ctx, `
			UPDATE projects SET name = COALESCE(?, name), repo_tag = COALESCE(?, repo_tag)
			WHERE id = ?`, u.Name, u.RepoTag, id)
		if err := mustAffect(res, err, "update project %d", id); err != nil {
			return err
		}
		p, err = w.GetProject(ctx, id)
		return err
	})
	return p, err
}

// DeleteProject deletes a project and everything in it, or returns
// [ErrNotFound]. It returns the ids of the deleted issues, so that the caller
// can remove their media folders after the transaction commits.
func (w *Writer) DeleteProject(ctx context.Context, id int64) (issueIDs []int64, err error) {
	err = w.atomic(ctx, func(w *Writer) error {
		rows, err := w.q.QueryContext(ctx, `SELECT id FROM issues WHERE project_id = ? ORDER BY id`, id)
		issueIDs, err = collect(rows, err, scanID)
		if err != nil {
			return wrap(err, "list issues of project %d", id)
		}
		res, err := w.q.ExecContext(ctx, `DELETE FROM projects WHERE id = ?`, id)
		return mustAffect(res, err, "delete project %d", id)
	})
	if err != nil {
		return nil, err
	}
	return issueIDs, nil
}
