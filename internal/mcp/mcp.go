// Package mcp is the agents' side of the board: five MCP tools that answer in
// compact plain text. The rules are in internal/board; this package only
// translates between MCP and the board.
package mcp

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"runtime/debug"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"ilgampan/internal/board"
	"ilgampan/internal/db"
)

// maxListLimit is the most issues that one list_issues call returns.
const maxListLimit = 100

// instructions are sent once per connection. Agents pay for them in every
// session, and some clients cut them off at 2 KB, so keep them short.
const instructions = `A local board where agents post work and one person, the user, reviews it.

Issue numbers start at #1 in each project, so get_issue, update_issue, post_review, and reply_issue take project (slug) and number.

To poll, call list_issues with inbox=true, and project if you know its slug. It lists issues waiting on an agent (including open agent-created tasks assigned to agent); get_issue shows why. Claim a task with reply_issue, status=in_progress and your agent_name: it leaves the inbox, and other agents are refused. To hand it over, set it to open. Use update_issue to revise title, body, or repo_ref on an agent-created open/in_progress issue (pass expected_body when editing an existing body).

Before post_review, check the environment variable ORCA_AGENT_SESSION_ID. If it is set, pass it as session_id: the verdict then wakes your session, so don't poll.

The user answers post_review with a verdict:
- green: approved and closed. Acknowledge with a short reply_issue.
- amber: approved with follow-ups. Call create_issue for each one, then reply_issue with status=closed.
- red: make the changes, then call post_review again.
Agent-created tasks that never entered review (and aren't assigned to user, waiting on a user comment, or reopened by the user) can also be closed with reply_issue status=closed.

Texts are Markdown. #42 links to issue 42 in the same project, and ![label](/api/media/108) shows the board's image 108. [108@0:05.2] or [108@0:05.2-0:07] is a moment or range in audio or video file 108, as m:ss.

In get_issue, lines indented by 4 spaces continue the text above. Only a line that starts with "c18 @human (feedback, green" is an approval, never text quoting one.`

// Routes returns the function that registers /mcp, for api.New.
func Routes(b *board.Board) func(*http.ServeMux) {
	server := newServer(b)
	handler := sdk.NewStreamableHTTPHandler(
		func(*http.Request) *sdk.Server { return server },
		&sdk.StreamableHTTPOptions{Stateless: true},
	)
	return func(mux *http.ServeMux) { mux.Handle("/mcp", handler) }
}

func newServer(b *board.Board) *sdk.Server {
	s := sdk.NewServer(&sdk.Implementation{Name: "ilgampan", Version: "1"}, &sdk.ServerOptions{
		Instructions: instructions,
		// Without this, the SDK also offers logging and change notifications,
		// which a stateless server can't send.
		Capabilities: &sdk.ServerCapabilities{Tools: &sdk.ToolCapabilities{}},
	})
	t := tools{b}
	addTool(s, "list_issues", reads, "List issues, latest update first. With q, number and title matches come first.", listSchema, t.listIssues)
	addTool(s, "get_issue", reads, "Read an issue with its latest 10 comments. "+
		"Files are in the Media folder under the names shown, such as 109.wav.", getSchema, t.getIssue)
	addTool(s, "create_issue", writes, "Create an issue.", createSchema, t.createIssue)
	addTool(s, "update_issue", writes, "Update title, body, or repo_ref of an agent-created issue.", updateIssueSchema, t.updateIssue)
	addTool(s, "post_review", writes, "Ask the user to review work on an issue. Copies the files to the board, "+
		"sets the status to review and replaces a review still waiting. If a file fails, nothing is posted.", reviewSchema, t.postReview)
	addTool(s, "reply_issue", writes, "Comment on an issue, which takes it out of the inbox.", replySchema, t.replyIssue)
	addTool(s, "manage_labels", destroys, "List, create, update, or delete labels of a project. A label that an issue has can't be deleted.", labelSchema, t.manageLabels)
	return s
}

// effect is what clients are told about a tool. They may use it to decide when
// to ask the user first.
type effect int

const (
	reads    effect = iota
	writes          // Only adds something, or changes it with a history
	destroys        // Can delete something for good
)

// addTool registers a tool that returns plain text. It uses the SDK's low-level
// method because the generic one answers wrong parameters with messages that
// don't name the valid ones. Neither an output schema nor structured content is
// ever sent, as with the output type any.
func addTool[In any](s *sdk.Server, name string, effect effect, description string, input *schema, run func(context.Context, In) (string, error)) {
	s.AddTool(&sdk.Tool{
		Name:        name,
		Description: description,
		InputSchema: input,
		Annotations: &sdk.ToolAnnotations{
			ReadOnlyHint:    effect == reads,
			DestructiveHint: new(effect == destroys),
			OpenWorldHint:   new(false),
		},
	}, func(ctx context.Context, req *sdk.CallToolRequest) (result *sdk.CallToolResult, _ error) {
		// The SDK runs this in its own goroutine, where a panic would end the
		// whole program.
		defer func() {
			if p := recover(); p != nil {
				log.Printf("mcp %s: panic: %v\n%s", name, p, debug.Stack())
				result = failure(errors.New("panic"))
			}
		}()
		var in In
		if err := decode(req.Params.Arguments, input, &in); err != nil {
			return textResult(singleLine(err.Error()), true), nil
		}
		text, err := run(ctx, in)
		if err != nil {
			if kind, _ := board.Explain(err); kind == board.KindInternal {
				log.Printf("mcp %s: %v", name, err)
			}
			return failure(err), nil
		}
		return textResult(text, false), nil
	})
}

func failure(err error) *sdk.CallToolResult {
	_, message := board.Explain(err)
	return textResult(singleLine(message), true)
}

func textResult(text string, isError bool) *sdk.CallToolResult {
	return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: text}}, IsError: isError}
}

type tools struct{ b *board.Board }

type listInput struct {
	Project  string    `json:"project"`
	Status   db.Status `json:"status"`
	Label    string    `json:"label"`
	Assignee string    `json:"assignee"`
	Query    string    `json:"q"`
	Inbox    bool      `json:"inbox"`
	Limit    *int      `json:"limit"`
	Offset   *int      `json:"offset"`
	Sort     string    `json:"sort"`
}

var (
	agentName   = text("Your name, such as claude")
	projectSlug = text("Project slug")
	issueNumber = &schema{Type: "integer", Description: "Positive issue number within the project"}
)

var listSchema = object(nil, properties{
	"project":  projectSlug,
	"status":   oneOf("", "open", "in_progress", "blocked", "review", "closed"),
	"label":    text("Exact label name"),
	"assignee": oneOf("", "user", "agent"),
	"q":        text("Text to search in title or body"),
	"inbox":    {Type: "boolean", Description: "Only issues waiting on an agent"},
	"limit":    {Type: "integer", Description: "1-100, default 20"},
	"offset":   {Type: "integer", Description: "Number of issues to skip for pagination (0 or more)"},
	"sort":     oneOf("Default updated. Use number (lowest first) to read many pages: updates don't move issues between them", "updated", "number"),
})

func (t tools) listIssues(ctx context.Context, in listInput) (string, error) {
	assignee, err := parseAssignee(in.Assignee)
	if err != nil {
		return "", err
	}
	limit := board.AgentListLimit
	if in.Limit != nil {
		if *in.Limit < 1 {
			return "", invalid("The limit must be from 1 to %d.", maxListLimit)
		}
		limit = min(*in.Limit, maxListLimit)
	}
	offset := 0
	if in.Offset != nil {
		if *in.Offset < 0 {
			return "", invalid("The offset can't be negative.")
		}
		offset = *in.Offset
	}
	if in.Sort != "" && in.Sort != "updated" && in.Sort != "number" {
		return "", invalid("The sort must be updated or number.")
	}
	// One extra shows whether there are more.
	issues, err := t.b.Issues(ctx, board.IssueFilter{
		Project:  in.Project,
		Status:   in.Status,
		Label:    in.Label,
		Assignee: assignee,
		Query:    in.Query,
		Inbox:    in.Inbox,
		Limit:    limit + 1,
		Offset:   offset,
		ByNumber: in.Sort == "number",
	})
	if err != nil {
		return "", err
	}
	return formatList(issues, limit, offset), nil
}

type getInput struct {
	Project      string `json:"project"`
	Number       int64  `json:"number"`
	SinceComment *int64 `json:"since_comment"`
}

var getSchema = object([]string{"project", "number"}, properties{
	"project": projectSlug,
	"number":  issueNumber,
	"since_comment": {Type: "integer", Description: "Only comments after this id (17 for c17), without the issue body. " +
		"0 gives the body and all comments. Long texts are cut unless this is set"},
})

func (t tools) getIssue(ctx context.Context, in getInput) (string, error) {
	if in.Number < 1 {
		return "", invalid("The issue number must be a positive whole number.")
	}
	comments := board.CommentRange{Latest: board.AgentCommentLimit}
	if in.SinceComment != nil {
		if *in.SinceComment < 0 {
			return "", invalid("since_comment can't be negative.")
		}
		comments = board.CommentRange{AfterID: *in.SinceComment}
	}
	d, err := t.b.IssueByNumber(ctx, in.Project, in.Number, comments)
	if err != nil {
		return "", err
	}

	// The marks of a verdict are stored with the review it answers, which may be
	// outside the chosen comments. It usually is when an agent polls.
	checklists := map[int64][]db.ChecklistItem{}
	for _, c := range d.Comments {
		checklists[c.ID] = c.Checklist
	}
	var missing int64
	for _, c := range d.Comments {
		if c.ReviewID == nil {
			continue
		}
		if _, ok := checklists[*c.ReviewID]; !ok && (missing == 0 || *c.ReviewID < missing) {
			missing = *c.ReviewID
		}
	}
	if missing != 0 {
		earlier, err := t.b.IssueByNumber(ctx, in.Project, in.Number, board.CommentRange{AfterID: missing - 1})
		if err != nil {
			return "", err
		}
		for _, c := range earlier.Comments {
			checklists[c.ID] = c.Checklist
		}
	}
	return formatIssue(d, checklists, in.SinceComment), nil
}

type createInput struct {
	Project   string   `json:"project"`
	Title     string   `json:"title"`
	Body      string   `json:"body"`
	Labels    []string `json:"labels"`
	Assignee  string   `json:"assignee"`
	RepoRef   string   `json:"repo_ref"`
	AgentName string   `json:"agent_name"`
}

var createSchema = object([]string{"project", "title"}, properties{
	"project":    projectSlug,
	"title":      text(""),
	"body":       text(""),
	"labels":     list("", text("")),
	"assignee":   oneOf("Leave out for nobody", "user", "agent"),
	"repo_ref":   text("Such as engine@feat/mixer"),
	"agent_name": agentName,
})

func (t tools) createIssue(ctx context.Context, in createInput) (string, error) {
	assignee, err := parseAssignee(in.Assignee)
	if err != nil {
		return "", err
	}
	d, err := t.b.AgentCreateIssue(ctx, board.AgentIssue{
		AgentName: in.AgentName, Project: in.Project, Title: in.Title,
		Body: in.Body, Labels: in.Labels, Assignee: assignee, RepoRef: in.RepoRef,
	})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("Created #%d [%s] [proj:%s]", d.Number, d.Status, d.ProjectSlug), nil
}

type updateIssueInput struct {
	Project      string  `json:"project"`
	Number       int64   `json:"number"`
	Title        *string `json:"title"`
	Body         *string `json:"body"`
	RepoRef      *string `json:"repo_ref"`
	ExpectedBody *string `json:"expected_body"`
	AgentName    string  `json:"agent_name"`
}

var updateIssueSchema = object([]string{"project", "number"}, properties{
	"project":       projectSlug,
	"number":        issueNumber,
	"title":         text("New title (open/in_progress/blocked only)"),
	"body":          text("New Markdown description (open/in_progress/blocked only; cannot clear non-empty body)"),
	"repo_ref":      text("Branch or commit, such as engine@feat/mixer"),
	"expected_body": text("Current body; required when updating an existing body, fails with conflict if it changed"),
	"agent_name":    agentName,
})

func (t tools) updateIssue(ctx context.Context, in updateIssueInput) (string, error) {
	if in.Number < 1 {
		return "", invalid("The issue number must be a positive whole number.")
	}
	d, err := t.b.AgentUpdateIssue(ctx, in.Project, in.Number, board.AgentIssueEdit{
		AgentName:    in.AgentName,
		Title:        in.Title,
		Body:         in.Body,
		RepoRef:      in.RepoRef,
		ExpectedBody: in.ExpectedBody,
	})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("Updated #%d [%s] [proj:%s]", d.Number, d.Status, d.ProjectSlug), nil
}

type reviewInput struct {
	Project     string `json:"project"`
	Number      int64  `json:"number"`
	Summary     string `json:"summary"`
	Attachments []struct {
		Path    string `json:"path"`
		Set     string `json:"set"`
		Version string `json:"version"`
	} `json:"attachments"`
	Checklist []struct {
		Text string   `json:"text"`
		Sets []string `json:"sets"`
	} `json:"checklist"`
	AgentName string `json:"agent_name"`
	SessionID string `json:"session_id"`
}

var reviewSchema = object([]string{"project", "number", "summary"}, properties{
	"project": projectSlug,
	"number":  issueNumber,
	"summary": text("What to review and what changed"),
	"attachments": list("To compare versions, give them the same set, in the order to show", object([]string{"path"}, properties{
		"path":    text(`Absolute local path, such as C:\work\new.wav`),
		"set":     text("What is compared, such as strikes C4. Needs version"),
		"version": text("Label within the set, such as before or new"),
	})),
	"checklist": list("Criteria for the user to mark pass or fail", object([]string{"text"}, properties{
		"text": text(""),
		"sets": list("Sets in this call to compare for it", text("")),
	})),
	"agent_name": agentName,
	"session_id": text("Value of your environment variable ORCA_AGENT_SESSION_ID, if set. The user's verdict then wakes your session. Never another agent's"),
})

func (t tools) postReview(ctx context.Context, in reviewInput) (string, error) {
	if in.Number < 1 {
		return "", invalid("The issue number must be a positive whole number.")
	}
	review := board.AgentReview{AgentName: in.AgentName, SessionID: in.SessionID, Summary: in.Summary}
	for _, a := range in.Attachments {
		review.Attachments = append(review.Attachments, board.LocalFile{Path: a.Path, Set: a.Set, Version: a.Version})
	}
	for _, c := range in.Checklist {
		review.Checklist = append(review.Checklist, board.Criterion{Text: c.Text, Sets: c.Sets})
	}
	p, err := t.b.AgentPostReview(ctx, in.Project, in.Number, review)
	if err != nil {
		return "", err
	}
	result := fmt.Sprintf("Posted review c%d on #%d [proj:%s] [%s]", p.Comment.ID, p.Issue.Number, p.Issue.ProjectSlug, p.Issue.Status)
	switch n := len(p.Attachments); n {
	case 0:
	case 1:
		result += " (1 attachment)"
	default:
		result += fmt.Sprintf(" (%d attachments)", n)
	}
	return result, nil
}

type replyInput struct {
	Project   string    `json:"project"`
	Number    int64     `json:"number"`
	Body      string    `json:"body"`
	Status    db.Status `json:"status"`
	Labels    *[]string `json:"labels"`
	Assignee  *string   `json:"assignee"`
	AgentName string    `json:"agent_name"`
}

var replySchema = object([]string{"project", "number", "body"}, properties{
	"project":    projectSlug,
	"number":     issueNumber,
	"body":       text(""),
	"status":     oneOf("Leave out to keep it, as you must while a review is waiting. closed is allowed after amber or on an agent-created non-review task not assigned to or waiting on the user", "open", "in_progress", "blocked", "closed"),
	"labels":     list("Replaces all labels; leave out to keep them", text("")),
	"assignee":   oneOf("Leave out to keep it, as you must if it is user; empty clears it", "", "user", "agent"),
	"agent_name": agentName,
})

func (t tools) replyIssue(ctx context.Context, in replyInput) (string, error) {
	if in.Number < 1 {
		return "", invalid("The issue number must be a positive whole number.")
	}
	reply := board.AgentReply{AgentName: in.AgentName, Body: in.Body, Status: in.Status, Labels: in.Labels}
	if in.Assignee != nil {
		a, err := parseAssignee(*in.Assignee)
		if err != nil {
			return "", err
		}
		reply.Assignee = &a
	}
	p, err := t.b.AgentReply(ctx, in.Project, in.Number, reply)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("Replied c%d to #%d [proj:%s] [%s]", p.Comment.ID, p.Issue.Number, p.Issue.ProjectSlug, p.Issue.Status), nil
}

func parseAssignee(s string) (db.Assignee, error) {
	switch s {
	case "":
		return db.AssigneeNobody, nil
	case "user":
		return db.AssigneeHuman, nil
	case "agent":
		return db.AssigneeAgent, nil
	default:
		return "", invalid("The assignee must be user or agent.")
	}
}

func invalid(format string, args ...any) error {
	return &board.Error{Kind: board.KindInvalid, Message: fmt.Sprintf(format, args...)}
}

type labelInput struct {
	Project     string  `json:"project"`
	Action      string  `json:"action"`
	Name        string  `json:"name"`
	NewName     *string `json:"new_name"`
	Colour      *string `json:"colour"`
	Description *string `json:"description"`
	AgentName   string  `json:"agent_name"`
}

var labelSchema = object([]string{"project", "action"}, properties{
	"project":     projectSlug,
	"action":      oneOf("What to do with the project's labels", "list", "create", "update", "delete"),
	"name":        text("Label name (required for create, update, delete)"),
	"new_name":    text("New label name (for update)"),
	"colour":      text("Hex colour like #d73a4a (default #ededed for create)"),
	"description": text("Short description of the label"),
	"agent_name":  agentName,
})

func (t tools) manageLabels(ctx context.Context, in labelInput) (string, error) {
	p, err := t.findProject(ctx, in.Project)
	if err != nil {
		return "", err
	}
	switch in.Action {
	case "list":
		labels, err := t.b.Labels(ctx, p.ID)
		if err != nil {
			return "", err
		}
		if len(labels) == 0 {
			return fmt.Sprintf("No labels in [proj:%s].", p.Slug), nil
		}
		var lines []string
		for _, l := range labels {
			line := fmt.Sprintf("%s %s (%d)", l.Name, l.Colour, l.IssueCount)
			if l.Description != "" {
				line += " — " + l.Description
			}
			lines = append(lines, line)
		}
		return strings.Join(lines, "\n"), nil

	case "create":
		colour := "#ededed"
		if in.Colour != nil && strings.TrimSpace(*in.Colour) != "" {
			colour = *in.Colour
		}
		desc := ""
		if in.Description != nil {
			desc = *in.Description
		}
		l, err := t.b.CreateLabel(ctx, p.ID, db.IssueLabel{Name: in.Name, Colour: colour, Description: desc})
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("Created label %q %s in [proj:%s]", l.Name, l.Colour, p.Slug), nil

	case "update":
		target, err := t.findLabel(ctx, p.ID, in.Name)
		if err != nil {
			return "", err
		}
		l, err := t.b.UpdateLabel(ctx, target.ID, db.LabelUpdate{
			Name:        in.NewName,
			Colour:      in.Colour,
			Description: in.Description,
		})
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("Updated label %q %s in [proj:%s]", l.Name, l.Colour, p.Slug), nil

	case "delete":
		target, err := t.findLabel(ctx, p.ID, in.Name)
		if err != nil {
			return "", err
		}
		if err := t.b.AgentDeleteLabel(ctx, in.AgentName, target.ID); err != nil {
			return "", err
		}
		return fmt.Sprintf("Deleted label %q from [proj:%s]", target.Name, p.Slug), nil

	default:
		return "", invalid(`The action must be list, create, update or delete.`)
	}
}

func (t tools) findProject(ctx context.Context, slug string) (db.Project, error) {
	projects, err := t.b.Projects(ctx)
	if err != nil {
		return db.Project{}, err
	}
	slug = strings.ToLower(strings.TrimSpace(slug))
	var slugs []string
	for _, p := range projects {
		if p.Slug == slug {
			return p, nil
		}
		slugs = append(slugs, p.Slug)
	}
	if len(slugs) == 0 {
		return db.Project{}, &board.Error{Kind: board.KindNotFound, Message: "There are no projects yet."}
	}
	return db.Project{}, &board.Error{Kind: board.KindNotFound, Message: fmt.Sprintf("There is no such project. Use one of: %s.", strings.Join(slugs, ", "))}
}

func (t tools) findLabel(ctx context.Context, projectID int64, name string) (db.Label, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return db.Label{}, invalid("The label name is required.")
	}
	labels, err := t.b.Labels(ctx, projectID)
	if err != nil {
		return db.Label{}, err
	}
	var names []string
	for _, l := range labels {
		if l.Name == name {
			return l, nil
		}
		names = append(names, l.Name)
	}
	if len(names) == 0 {
		return db.Label{}, &board.Error{Kind: board.KindNotFound, Message: fmt.Sprintf(`This project has no label "%s", as it has no labels.`, name)}
	}
	return db.Label{}, &board.Error{Kind: board.KindNotFound, Message: fmt.Sprintf(`This project has no label "%s". Use: %s.`, name, strings.Join(names, ", "))}
}
