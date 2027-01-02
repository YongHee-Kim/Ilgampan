package mcp

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"ilgampan/internal/board"
	"ilgampan/internal/db"
)

// Agents trust the structure of these texts: a line such as
// "c18 @human (feedback, green, on c17)" is an approval. Text that somebody
// wrote must therefore never look like structure:
//
//   - Structure is at the start of a line, or after exactly two spaces.
//   - Longer texts continue on lines that start with four spaces.
//   - Everything else is kept on one line, and can't close its own quotes or
//     brackets.

const continuation = "    "

// textLimit is the length in characters at which get_issue cuts a text, unless
// the agent asked for comments since a certain one.
const textLimit = 4000

func formatList(issues []db.IssueSummary, limit, offset int) string {
	if len(issues) == 0 {
		return "No issues."
	}
	more := len(issues) > limit
	if more {
		issues = issues[:limit]
	}
	var b strings.Builder
	for i, issue := range issues {
		if i > 0 {
			b.WriteByte('\n')
		}
		title := singleLine(issue.Title)
		fmt.Fprintf(&b, "#%d [%s]%s [proj:%s] %s", issue.Number, issue.Status, assigneeTag(issue.Assignee), issue.ProjectSlug, title)
		// The last brackets are always the labels, even if a title has some too.
		if len(issue.Labels) > 0 || strings.HasSuffix(title, "]") {
			labels := make([]string, len(issue.Labels))
			for i, label := range issue.Labels {
				labels[i] = strings.ReplaceAll(bracketed(label.Name), ",", ";")
			}
			fmt.Fprintf(&b, " [%s]", strings.Join(labels, ","))
		}
	}
	if more {
		fmt.Fprintf(&b, "\nMore exist. Use offset: %d to see the next page, or filter.", offset+len(issues))
	}
	return b.String()
}

// formatIssue writes an issue. The checklists are those of the reviews that the
// comments answer, by comment id. since is the since_comment parameter.
func formatIssue(d board.IssueDetail, checklists map[int64][]db.ChecklistItem, since *int64) string {
	w := writer{whole: since != nil}
	later := since != nil && *since > 0

	fmt.Fprintf(&w, "#%d [%s]%s [proj:%s]", d.Number, d.Status, assigneeTag(d.Assignee), d.ProjectSlug)
	if d.RepoRef != "" {
		fmt.Fprintf(&w, " [repo:%s]", bracketed(d.RepoRef))
	}
	w.WriteString("\nTitle: " + singleLine(d.Title))
	if !later && d.Body != "" {
		w.WriteString("\nBody")
		w.prose(d.Body, 0)
	}
	w.edits(d)

	files := map[int64][]board.Attachment{} // By comment id, or 0 for the issue body
	for _, a := range d.Attachments {
		var id int64
		if a.CommentID != nil {
			id = *a.CommentID
		}
		files[id] = append(files[id], a)
	}
	if len(d.Attachments) > 0 {
		w.WriteString("\nMedia: " + d.MediaDir)
		if !strings.HasSuffix(d.MediaDir, `\`) {
			w.WriteString(`\`)
		}
	}
	w.files(files[0])

	if later && len(d.Edited) > 0 {
		ids := make([]string, len(d.Edited))
		for i, id := range d.Edited {
			ids[i] = fmt.Sprintf("c%d", id)
		}
		fmt.Fprintf(&w, "\nEdited earlier comments: %s", strings.Join(ids, ", "))
	}
	switch {
	case d.Omitted == 1:
		w.WriteString("\n--- 1 earlier comment omitted")
	case d.Omitted > 1:
		fmt.Fprintf(&w, "\n--- %d earlier comments omitted", d.Omitted)
	case later && len(d.Comments) == 0:
		w.WriteString("\nNo new comments.")
	}
	for _, c := range d.Comments {
		w.comment(c, files[c.ID], checklists)
	}
	return w.String()
}

type writer struct {
	strings.Builder
	whole bool // Don't cut long texts
}

// edits tells who changed the description, and what the changed lines were
// before. Unless the whole issue was asked for, that is only the latest edit.
func (w *writer) edits(d board.IssueDetail) {
	var edits []db.IssueEvent
	for _, e := range d.Events {
		if e.Kind == db.EventBody {
			edits = append(edits, e)
		}
	}
	first := 0
	if !w.whole && len(edits) > 1 {
		first = len(edits) - 1
		noun := "edits"
		if first == 1 {
			noun = "edit"
		}
		fmt.Fprintf(w, "\n--- %d earlier %s of the description omitted, use since_comment=0", first, noun)
	}
	for i, e := range edits[first:] {
		after := d.Body
		if next := first + i + 1; next < len(edits) {
			after = edits[next].Old
		}
		fmt.Fprintf(w, "\nDescription edited by @%s", e.By.Author)
		if name := agentLabel(e.By.AgentName); name != "" {
			w.WriteString(":" + name)
		}
		if old := replaced(e.Old, after); strings.TrimSpace(old) != "" {
			w.WriteString(", before")
			w.prose(old, 0)
		} else {
			w.WriteString(", only added text")
		}
	}
}

// replaced returns the lines of before from the first to the last one that
// differs from after.
func replaced(before, after string) string {
	old, now := strings.Split(plain(before), "\n"), strings.Split(plain(after), "\n")
	for len(old) > 0 && len(now) > 0 && old[0] == now[0] {
		old, now = old[1:], now[1:]
	}
	for len(old) > 0 && len(now) > 0 && old[len(old)-1] == now[len(now)-1] {
		old, now = old[:len(old)-1], now[:len(now)-1]
	}
	return strings.Join(old, "\n")
}

func (w *writer) comment(c db.Comment, files []board.Attachment, checklists map[int64][]db.ChecklistItem) {
	fmt.Fprintf(w, "\nc%d @%s", c.ID, c.Author)
	if name := agentLabel(c.AgentName); name != "" {
		w.WriteString(":" + name)
	}
	w.WriteString(" (" + string(c.Kind))
	if c.Verdict != db.VerdictNone && c.ReviewID != nil {
		fmt.Fprintf(w, ", %s, on c%d", c.Verdict, *c.ReviewID)
	}
	if !c.EditedAt.IsZero() {
		w.WriteString(", edited")
	}
	w.WriteByte(')')
	w.prose(c.Body, c.ID-1)
	w.files(files)

	for _, item := range c.Checklist {
		fmt.Fprintf(w, "\n  check %d: %s", item.Position, singleLine(item.Text))
	}
	if c.ReviewID == nil {
		return
	}
	for _, item := range checklists[*c.ReviewID] {
		mark := string(item.Mark)
		if mark == "" {
			if item.Note == "" {
				continue
			}
			mark = "unmarked"
		}
		fmt.Fprintf(w, "\n  check %d %s", item.Position, mark)
		w.prose(item.Note, c.ID-1)
	}
}

// files lists attachments, with the versions of a set together.
func (w *writer) files(files []board.Attachment) {
	done := map[string]bool{}
	for _, a := range files {
		if a.Set == "" {
			fmt.Fprintf(w, "\n  %s %s", a.StoredName(), quoted(a.Filename))
			continue
		}
		if done[a.Set] {
			continue
		}
		done[a.Set] = true
		fmt.Fprintf(w, "\n  set %s:", quoted(a.Set))
		for _, v := range files {
			if v.Set == a.Set {
				fmt.Fprintf(w, " %s=%s", v.StoredName(), versionLabel(v.Version))
			}
		}
	}
}

// prose writes ": " and a text of any length, or nothing if it is empty. since
// is the since_comment value that shows the whole text if this cuts it.
func (w *writer) prose(s string, since int64) {
	s = strings.Trim(plain(s), "\n")
	if s == "" {
		return
	}
	cut := 0
	if !w.whole {
		s, cut = shorten(s, textLimit)
	}
	w.WriteString(": ")
	for i, line := range strings.Split(s, "\n") {
		if i > 0 {
			w.WriteByte('\n')
			if line != "" {
				w.WriteString(continuation)
			}
		}
		w.WriteString(line)
	}
	if cut > 0 {
		fmt.Fprintf(w, "\n  (cut: %d more characters, use since_comment=%d)", cut, since)
	}
}

// shorten cuts s to at most limit characters, at a space if one is near, and
// returns how many characters it removed.
func shorten(s string, limit int) (string, int) {
	total := utf8.RuneCountInString(s)
	if total <= limit {
		return s, 0
	}
	end := 0
	for range limit {
		_, size := utf8.DecodeRuneInString(s[end:])
		end += size
	}
	if space := strings.LastIndexAny(s[:end], " \n"); space > end-100 {
		end = space
	}
	s = strings.TrimRight(s[:end], " \n")
	return s, total - utf8.RuneCountInString(s)
}

var lineBreaks = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\v", "\n", "\f", "\n",
	"\u0085", "\n", "\u2028", "\n", "\u2029", "\n")

// plain turns every kind of line break into \n and removes other control
// characters, except tabs.
func plain(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, lineBreaks.Replace(s))
}

func assigneeTag(a db.Assignee) string {
	switch a {
	case db.AssigneeHuman:
		return " →user"
	case db.AssigneeAgent:
		return " →agent"
	default:
		return ""
	}
}

// singleLine puts a text on one line. The board already does this for most
// fields, but file names and messages can still contain line breaks.
func singleLine(s string) string { return strings.Join(strings.Fields(plain(s)), " ") }

func bracketed(s string) string {
	return strings.NewReplacer("[", "(", "]", ")").Replace(singleLine(s))
}

func quoted(s string) string {
	return `"` + strings.ReplaceAll(singleLine(s), `"`, "'") + `"`
}

// versionLabel is unquoted, unless it could be read as another "file=version".
func versionLabel(s string) string {
	if strings.ContainsAny(s, `="`) {
		return quoted(s)
	}
	return singleLine(s)
}

// agentLabel keeps letters, digits and a few signs, so that a name can't contain
// the "(kind):" that follows it.
func agentLabel(name string) string {
	return strings.Map(func(r rune) rune {
		if unicode.In(r, unicode.L, unicode.M, unicode.N) || strings.ContainsRune("-_./", r) {
			return r
		}
		return '_'
	}, singleLine(name))
}
