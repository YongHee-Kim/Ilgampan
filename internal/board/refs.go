package board

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"ilgampan/internal/db"
)

const (
	maxRefIDs    = 100 // Numbers in one request
	maxFoundRefs = 8
	maxExcerpt   = 160 // Characters
)

// IssueRef is what the page shows of an issue that another text refers to.
type IssueRef struct {
	db.IssueSummary
	Excerpt string // The start of the description as plain text
}

// Refs returns the issues of a project with the given numbers, in that order and
// each only once. It leaves out those that don't exist.
func (b *Board) Refs(ctx context.Context, projectID int64, numbers []int64) ([]IssueRef, error) {
	if len(numbers) > maxRefIDs {
		return nil, invalid("There are %d issue numbers. The limit is %d.", len(numbers), maxRefIDs)
	}
	var refs []IssueRef
	err := b.db.View(ctx, func(r *db.Reader) error {
		if _, err := getProject(ctx, r, projectID); err != nil {
			return err
		}
		var err error
		refs, err = readRefs(numbers, func(number int64) (db.Issue, error) {
			return r.GetIssueByNumber(ctx, projectID, number)
		})
		return err
	})
	return refs, err
}

// FindRefs returns a few issues for what the user typed after a #: numbers that
// start with q, then titles that contain it. Unless projectID is 0, they are all
// of that project.
func (b *Board) FindRefs(ctx context.Context, q string, projectID int64) ([]IssueRef, error) {
	c := checker{}
	c.line(&q, "search text", maxQuery)
	if c.err != nil {
		return nil, c.err
	}
	var refs []IssueRef
	err := b.db.View(ctx, func(r *db.Reader) error {
		ids, err := r.FindIssues(ctx, q, projectID, maxFoundRefs)
		if err != nil {
			return err
		}
		refs, err = refsByID(ctx, r, ids)
		return err
	})
	return refs, err
}

func refsByID(ctx context.Context, r *db.Reader, ids []int64) ([]IssueRef, error) {
	return readRefs(ids, func(id int64) (db.Issue, error) { return r.GetIssue(ctx, id) })
}

// readRefs gets each issue once and leaves out those that don't exist.
func readRefs(keys []int64, get func(int64) (db.Issue, error)) ([]IssueRef, error) {
	refs := []IssueRef{}
	done := map[int64]bool{}
	for _, key := range keys {
		if done[key] {
			continue
		}
		done[key] = true
		i, err := get(key)
		if errors.Is(err, db.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		refs = append(refs, IssueRef{IssueSummary: i.IssueSummary, Excerpt: excerpt(i.Body)})
	}
	return refs, nil
}

// mentionedIn returns the other issues of the project that mention an issue in
// their description or a comment, by number. In another project, the same number
// means another issue.
func mentionedIn(ctx context.Context, r *db.Reader, issue db.Issue) ([]IssueRef, error) {
	// This also finds #421 and code. The parser decides, but reads only these.
	texts, err := r.TextsWith(ctx, issue.ProjectID, fmt.Sprintf("#%d", issue.Number), issue.ID)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for _, t := range texts {
		if !slices.Contains(ids, t.IssueID) && slices.Contains(mentions(t.Body), issue.Number) {
			ids = append(ids, t.IssueID)
		}
	}
	return refsByID(ctx, r, ids)
}

// excerpt returns the start of a text without its Markdown, on one line.
func excerpt(text string) string {
	// A cut in the middle of a long text can't change how it starts.
	if len(text) > 20*maxExcerpt {
		text = strings.ToValidUTF8(text[:20*maxExcerpt], "")
	}
	var b strings.Builder
	for _, piece := range parseMarkdown(text).pieces {
		switch piece.kind {
		case pieceBreak:
			b.WriteByte(' ')
		case piecePicture:
		default:
			b.WriteString(piece.text)
		}
	}
	line := strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		// Direction characters could make the rest of the card look different.
		if unicode.IsControl(r) && !unicode.IsSpace(r) || '\u202a' <= r && r <= '\u202e' || '\u2066' <= r && r <= '\u2069' {
			return -1
		}
		return r
	}, b.String())), " ")
	if utf8.RuneCountInString(line) <= maxExcerpt {
		return line
	}
	return strings.TrimSpace(string([]rune(line)[:maxExcerpt-1])) + "…"
}
