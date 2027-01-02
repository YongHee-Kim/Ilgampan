package db

import "time"

// Status is the state of an issue.
type Status string

// The issue states.
const (
	StatusOpen       Status = "open"
	StatusInProgress Status = "in_progress"
	StatusBlocked    Status = "blocked"
	StatusReview     Status = "review"
	StatusClosed     Status = "closed"
)

// Author tells whether the user or an agent wrote something.
type Author string

// The authors.
const (
	AuthorHuman Author = "human"
	AuthorAgent Author = "agent"
)

// Actor is who makes a change.
type Actor struct {
	Author    Author
	AgentName string // Optional, and empty for the user
}

// Assignee is who should work on an issue.
type Assignee string

// The assignees.
const (
	AssigneeNobody Assignee = ""
	AssigneeHuman  Assignee = "human"
	AssigneeAgent  Assignee = "agent"
)

// CommentKind is the purpose of a comment.
type CommentKind string

// The kinds of comment.
const (
	KindNote          CommentKind = "note"
	KindReviewRequest CommentKind = "review_request"
	KindFeedback      CommentKind = "feedback"
)

// Verdict is the user's answer to a review.
type Verdict string

// The verdicts. VerdictNone is the value for a comment that isn't a verdict.
const (
	VerdictNone  Verdict = ""
	VerdictGreen Verdict = "green"
	VerdictAmber Verdict = "amber"
	VerdictRed   Verdict = "red"
)

// Mark is the user's answer to a checklist item.
type Mark string

// The marks. MarkNone means that the item hasn't been answered.
const (
	MarkNone Mark = ""
	MarkPass Mark = "pass"
	MarkFail Mark = "fail"
)

// WaitingOn tells who should act next on an issue.
type WaitingOn string

// The values of WaitingOn.
const (
	WaitingOnNobody WaitingOn = ""
	WaitingOnAgent  WaitingOn = "agent" // The issue is in the agent inbox.
	WaitingOnHuman  WaitingOn = "human" // The issue is in review and not in the inbox.
)

// Project is a project with the number of its issues in each state.
type Project struct {
	ID        int64
	Slug      string
	Name      string
	RepoTag   string
	CreatedAt time.Time
	Counts    StatusCounts
}

// StatusCounts is a number of issues for each state.
type StatusCounts struct {
	Open       int
	InProgress int
	Blocked    int
	Review     int
	Closed     int
}

// NewProject holds the values for [Writer.CreateProject].
type NewProject struct {
	Slug    string
	Name    string
	RepoTag string
}

// ProjectUpdate holds the changes for [Writer.UpdateProject]. Nil fields stay as
// they are.
type ProjectUpdate struct {
	Name    *string
	RepoTag *string
}

// IssueLabel is a label as an issue shows it.
type IssueLabel struct {
	Name        string `json:"name"` // Trimmed, lowercase
	Colour      string `json:"colour"`
	Description string `json:"description"`
}

// Label is a label of a project.
type Label struct {
	ID        int64
	ProjectID int64
	IssueLabel
	IssueCount int
}

// LabelUpdate holds the changes for [Writer.UpdateLabel]. Nil fields stay as
// they are.
type LabelUpdate struct {
	Name        *string
	Colour      *string
	Description *string
}

// EventKind is what changed in an [IssueEvent].
type EventKind string

// The kinds of event.
const (
	EventStatus       EventKind = "status" // Old and New are both in_progress if an agent claimed the issue
	EventTitle        EventKind = "title"
	EventAssignee     EventKind = "assignee"
	EventLabelAdded   EventKind = "label_added"
	EventLabelRemoved EventKind = "label_removed"
	EventBody         EventKind = "body"
	EventRepoRef      EventKind = "repo_ref"
)

// IssueEvent is one change in the history of an issue.
type IssueEvent struct {
	ID        int64
	By        Actor
	Kind      EventKind
	Old       string // For labels, only one of Old and New is set
	New       string
	CreatedAt time.Time
}

// IssueSummary is an issue as shown in a list, without its body.
type IssueSummary struct {
	ID              int64 // Unique on the whole board
	Number          int64 // What people see: 1, 2, 3... in each project, never used twice
	ProjectID       int64
	ProjectSlug     string
	Author          Author
	AgentName       string
	Title           string
	Status          Status
	Labels          []IssueLabel // Alphabetical, never nil
	Assignee        Assignee
	RepoRef         string
	CreatedAt       time.Time
	UpdatedAt       time.Time
	CommentCount    int
	AttachmentCount int     // Without drafts
	LatestVerdict   Verdict // The last verdict given, even if a newer review awaits one
	WaitingOn       WaitingOn
}

// LabelNames returns the names of the issue's labels.
func (s IssueSummary) LabelNames() []string {
	names := make([]string, len(s.Labels))
	for i, l := range s.Labels {
		names[i] = l.Name
	}
	return names
}

// Issue is an issue with its body.
type Issue struct {
	IssueSummary
	Body string
}

// NewIssue holds the values for [Writer.CreateIssue].
type NewIssue struct {
	ProjectID int64
	Author    Author
	AgentName string
	Title     string
	Status    Status   // Empty means StatusOpen
	Labels    []string // Names
	Assignee  Assignee
	RepoRef   string
	Body      string
}

// IssueUpdate holds the changes for [Writer.UpdateIssue]. Nil fields stay as
// they are.
type IssueUpdate struct {
	Title       *string
	Status      *Status
	Labels      *[]string // Names. Replaces all labels
	Assignee    *Assignee
	RepoRef     *string
	Body        *string
	SkipHistory bool // Do not write issue_events (for initial upload placeholder rewrites)
}

// IssueFilter selects issues for [Reader.ListIssues]. Conditions are combined,
// and a zero field sets no condition.
type IssueFilter struct {
	ProjectID int64
	Status    Status
	Label     string // Exact match
	Assignee  Assignee
	Query     string // Text to find in the title or body, ignoring ASCII case
	Inbox     bool   // Only issues waiting on an agent
	Limit     int    // Zero means no limit
	Offset    int    // Number of matching rows to skip
	ByNumber  bool   // Lowest number first, whatever Query is
}

// Comment is a comment with its checklist.
type Comment struct {
	ID        int64
	IssueID   int64
	Author    Author
	AgentName string
	SessionID string // Of the agent that posted a review. Empty if unknown
	Kind      CommentKind
	Body      string
	Verdict   Verdict
	ReviewID  *int64 // The review that a verdict answers, otherwise nil
	CreatedAt time.Time
	EditedAt  time.Time       // Zero if never edited
	Checklist []ChecklistItem // In order, never nil
}

// NewComment holds the values for [Writer.AddComment]. Verdict and ReviewID go
// together: set both or neither.
type NewComment struct {
	IssueID   int64
	Author    Author
	AgentName string
	SessionID string      // Of the agent that posted a review. Empty if unknown
	Kind      CommentKind // Empty means KindNote
	Body      string
	Verdict   Verdict
	ReviewID  *int64
	Checklist []NewChecklistItem // Numbered from 1 in the order given
}

// CommentFilter selects comments for [Reader.ListComments]. Conditions are
// combined, and a zero field sets no condition.
type CommentFilter struct {
	AfterID int64 // Only comments with a higher id
	Latest  int   // Only this many of the newest comments
}

// ChecklistItem is one criterion of a review, with the user's answer.
type ChecklistItem struct {
	ID        int64
	CommentID int64 // The review request
	Position  int   // From 1
	Text      string
	Sets      []string // Names of the sets to compare, never nil
	Mark      Mark
	Note      string
}

// NewChecklistItem is a criterion to add with a review request.
type NewChecklistItem struct {
	Text string
	Sets []string
}

// ReviewState is the latest review on an issue and its answer.
type ReviewState struct {
	ReviewID int64
	Verdict  Verdict // VerdictNone until the user answers this review
}

// Attachment is the record of a media file.
type Attachment struct {
	ID          int64
	IssueID     int64
	IssueNumber int64
	ProjectSlug string
	CommentID   *int64 // Nil for a draft, or if it belongs to the issue body
	Set         string // Set and Version are both empty or both filled
	Version     string
	Filename    string // Original name, for display only
	Ext         string // Lowercase, with the dot
	MimeType    string
	SizeBytes   int64
	Draft       bool
	CreatedAt   time.Time
}

// NewAttachment holds the values for [Writer.AddAttachment].
type NewAttachment struct {
	IssueID   int64
	CommentID *int64
	Set       string
	Version   string
	Filename  string
	Ext       string
	MimeType  string
	SizeBytes int64
	Draft     bool
}
