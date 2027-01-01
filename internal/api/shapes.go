package api

import (
	"fmt"
	"time"

	"ilgampan/internal/board"
	"ilgampan/internal/db"
)

// The types below are the contract's response shapes, and web/src/lib/types.ts
// has the same ones. No field may use omitempty, and only pointers may be null.

type health struct {
	Status       string `json:"status"`
	MaxFileBytes int64  `json:"max_file_bytes"`
}

type project struct {
	ID        int64  `json:"id"`
	Slug      string `json:"slug"`
	Name      string `json:"name"`
	RepoTag   string `json:"repo_tag"`
	CreatedAt string `json:"created_at"`
	Counts    counts `json:"counts"`
}

type counts struct {
	Open       int `json:"open"`
	InProgress int `json:"in_progress"`
	Blocked    int `json:"blocked"`
	Review     int `json:"review"`
	Closed     int `json:"closed"`
}

type issueLabel struct {
	Name        string `json:"name"`
	Colour      string `json:"colour"`
	Description string `json:"description"`
}

type label struct {
	ID          int64  `json:"id"`
	ProjectID   int64  `json:"project_id"`
	Name        string `json:"name"`
	Colour      string `json:"colour"`
	Description string `json:"description"`
	IssueCount  int    `json:"issue_count"`
}

type issueSummary struct {
	ID              int64        `json:"id"`
	Number          int64        `json:"number"` // Within the project
	ProjectID       int64        `json:"project_id"`
	ProjectSlug     string       `json:"project_slug"`
	Author          db.Author    `json:"author"`
	AgentName       string       `json:"agent_name"`
	Title           string       `json:"title"`
	Status          db.Status    `json:"status"`
	Labels          []issueLabel `json:"labels"`
	Assignee        db.Assignee  `json:"assignee"`
	RepoRef         string       `json:"repo_ref"`
	CreatedAt       string       `json:"created_at"`
	UpdatedAt       string       `json:"updated_at"`
	CommentCount    int          `json:"comment_count"`
	AttachmentCount int          `json:"attachment_count"`
	LatestVerdict   db.Verdict   `json:"latest_verdict"`
	WaitingOn       db.WaitingOn `json:"waiting_on"`
}

type issueDetail struct {
	issueSummary
	Body        string       `json:"body"`
	Comments    []comment    `json:"comments"`
	Attachments []attachment `json:"attachments"`
	Events      []issueEvent `json:"events"`
	MentionedIn []issueRef   `json:"mentioned_in"`
}

type issueEvent struct {
	ID        int64        `json:"id"`
	Author    db.Author    `json:"author"`
	AgentName string       `json:"agent_name"`
	CreatedAt string       `json:"created_at"`
	Kind      db.EventKind `json:"kind"`
	Old       string       `json:"old"`
	New       string       `json:"new"`
}

type issueRef struct {
	ID          int64        `json:"id"`
	Number      int64        `json:"number"`
	ProjectID   int64        `json:"project_id"`
	Title       string       `json:"title"`
	Status      db.Status    `json:"status"`
	ProjectSlug string       `json:"project_slug"`
	Labels      []issueLabel `json:"labels"`
	Author      db.Author    `json:"author"`
	AgentName   string       `json:"agent_name"`
	CreatedAt   string       `json:"created_at"`
	Excerpt     string       `json:"excerpt"`
}

type comment struct {
	ID        int64           `json:"id"`
	Author    db.Author       `json:"author"`
	AgentName string          `json:"agent_name"`
	Kind      db.CommentKind  `json:"kind"`
	Body      string          `json:"body"`
	Verdict   db.Verdict      `json:"verdict"`
	ReviewID  *int64          `json:"review_id"`
	CreatedAt string          `json:"created_at"`
	EditedAt  string          `json:"edited_at"` // Empty if never edited
	Wakes     bool            `json:"wakes_agent"`
	Checklist []checklistItem `json:"checklist"`
}

type checklistItem struct {
	ID       int64    `json:"id"`
	Position int      `json:"position"`
	Text     string   `json:"text"`
	Sets     []string `json:"sets"`
	Mark     db.Mark  `json:"mark"`
	Note     string   `json:"note"`
}

type attachment struct {
	ID        int64           `json:"id"`
	CommentID *int64          `json:"comment_id"`
	Set       string          `json:"set"`
	Version   string          `json:"version"`
	Filename  string          `json:"filename"`
	Ext       string          `json:"ext"`
	MimeType  string          `json:"mime_type"`
	SizeBytes int64           `json:"size_bytes"`
	MediaType board.MediaType `json:"media_type"`
	URL       string          `json:"url"`
	CreatedAt string          `json:"created_at"`
}

// each converts a list. The result is never nil, so it can't become null.
func each[T, U any](list []T, convert func(T) U) []U {
	out := make([]U, len(list))
	for i, v := range list {
		out[i] = convert(v)
	}
	return out
}

func same(s string) string { return s }

// timeJSON formats a time as in the contract, such as 2026-12-29T21:30:00Z.
func timeJSON(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05Z") }

func projectJSON(p db.Project) project {
	return project{
		ID: p.ID, Slug: p.Slug, Name: p.Name, RepoTag: p.RepoTag, CreatedAt: timeJSON(p.CreatedAt),
		Counts: counts(p.Counts),
	}
}

func issueLabelJSON(l db.IssueLabel) issueLabel { return issueLabel(l) }

func labelJSON(l db.Label) label {
	return label{
		ID: l.ID, ProjectID: l.ProjectID, Name: l.Name, Colour: l.Colour, Description: l.Description,
		IssueCount: l.IssueCount,
	}
}

func summaryJSON(i db.IssueSummary) issueSummary {
	return issueSummary{
		ID: i.ID, Number: i.Number, ProjectID: i.ProjectID, ProjectSlug: i.ProjectSlug, Author: i.Author, AgentName: i.AgentName,
		Title: i.Title, Status: i.Status, Labels: each(i.Labels, issueLabelJSON), Assignee: i.Assignee, RepoRef: i.RepoRef,
		CreatedAt: timeJSON(i.CreatedAt), UpdatedAt: timeJSON(i.UpdatedAt),
		CommentCount: i.CommentCount, AttachmentCount: i.AttachmentCount,
		LatestVerdict: i.LatestVerdict, WaitingOn: i.WaitingOn,
	}
}

func detailJSON(d board.IssueDetail) issueDetail {
	return issueDetail{
		issueSummary: summaryJSON(d.IssueSummary),
		Body:         d.Body,
		Comments:     each(d.Comments, commentJSON),
		Attachments:  each(d.Attachments, attachmentJSON),
		Events:       each(d.Events, eventJSON),
		MentionedIn:  each(d.MentionedIn, refJSON),
	}
}

func eventJSON(e db.IssueEvent) issueEvent {
	return issueEvent{
		ID: e.ID, Author: e.By.Author, AgentName: e.By.AgentName, CreatedAt: timeJSON(e.CreatedAt),
		Kind: e.Kind, Old: e.Old, New: e.New,
	}
}

func refJSON(r board.IssueRef) issueRef {
	return issueRef{
		ID: r.ID, Number: r.Number, ProjectID: r.ProjectID, Title: r.Title, Status: r.Status,
		ProjectSlug: r.ProjectSlug, Labels: each(r.Labels, issueLabelJSON),
		Author: r.Author, AgentName: r.AgentName, CreatedAt: timeJSON(r.CreatedAt), Excerpt: r.Excerpt,
	}
}

func commentJSON(c db.Comment) comment {
	edited := ""
	if !c.EditedAt.IsZero() {
		edited = timeJSON(c.EditedAt)
	}
	return comment{
		ID: c.ID, Author: c.Author, AgentName: c.AgentName, Kind: c.Kind, Body: c.Body,
		Verdict: c.Verdict, ReviewID: c.ReviewID, CreatedAt: timeJSON(c.CreatedAt), EditedAt: edited, Wakes: c.SessionID != "",
		Checklist: each(c.Checklist, func(i db.ChecklistItem) checklistItem {
			return checklistItem{
				ID: i.ID, Position: i.Position, Text: i.Text, Sets: each(i.Sets, same), Mark: i.Mark, Note: i.Note,
			}
		}),
	}
}

func attachmentJSON(a board.Attachment) attachment {
	return attachment{
		ID: a.ID, CommentID: a.CommentID, Set: a.Set, Version: a.Version, Filename: a.Filename, Ext: a.Ext,
		MimeType: a.MimeType, SizeBytes: a.SizeBytes, MediaType: a.MediaType,
		URL: fmt.Sprintf("/api/media/%d", a.ID), CreatedAt: timeJSON(a.CreatedAt),
	}
}
