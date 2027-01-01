package board

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"ilgampan/internal/db"
)

// The longest texts, in characters, and the longest lists. They are far above
// normal use and only stop mistakes, such as a whole file sent as a title.
const (
	maxName        = 100 // Project names and tags, sets, versions
	maxTitle       = 200
	maxRef         = 200
	maxAgentName   = 50
	maxLabel       = 50
	maxDescription = 200 // Of a label
	maxFilename    = 255
	maxCriterion   = 1_000 // The text of a checklist item
	maxNote        = 10_000
	maxBody        = 100_000
	maxQuery       = 200

	maxLabels        = 20
	maxProjectLabels = 100
	maxChecklist     = 100
	maxAttachments   = 200 // In one comment
)

// checker tidies and checks text fields in place. It keeps the first problem,
// so a method can check all its fields and then look at err once.
type checker struct{ err error }

func (c *checker) fail(format string, args ...any) {
	if c.err == nil {
		c.err = invalid(format, args...)
	}
}

// line is for single-line fields. It trims the text and turns line breaks and
// repeated spaces into one space, so that text can't imitate other lines in the
// plain text that agents read.
func (c *checker) line(field *string, name string, limit int) {
	if !c.valid(*field, name) {
		return
	}
	*field = strings.Join(strings.Fields(*field), " ")
	if strings.ContainsFunc(*field, unicode.IsControl) {
		c.fail("The %s contains control characters.", name)
	}
	c.length(*field, name, limit)
}

// sessionID is an Orca session, such as a UUID or codex_358a4a8a_2429. It can't
// start with a hyphen, because it becomes an argument of a command.
var sessionID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,99}$`)

// session checks the ID of an agent's session. Orca also writes it with a prefix.
func (c *checker) session(field *string) {
	*field = strings.TrimPrefix(strings.TrimSpace(*field), "orca_session_id:")
	if *field != "" && !sessionID.MatchString(*field) {
		c.fail("The session_id must be the value of ORCA_AGENT_SESSION_ID. Leave it out if that isn't set.")
	}
}

// required is like line, for fields that can't be empty.
func (c *checker) required(field *string, name string, limit int) {
	c.line(field, name, limit)
	if *field == "" {
		c.fail("The %s can't be empty.", name)
	}
}

// prose is for Markdown. It removes only trailing space, because leading space
// has a meaning there. Text with nothing but space becomes empty.
func (c *checker) prose(field *string, name string, limit int) {
	if !c.valid(*field, name) {
		return
	}
	*field = strings.TrimRightFunc(*field, unicode.IsSpace)
	if strings.ContainsRune(*field, 0) {
		c.fail("The %s contains a null character.", name)
	}
	c.length(*field, name, limit)
}

func (c *checker) valid(text, name string) bool {
	if !utf8.ValidString(text) {
		c.fail("The %s isn't valid UTF-8 text.", name)
		return false
	}
	return true
}

func (c *checker) length(text, name string, limit int) {
	if n := utf8.RuneCountInString(text); n > limit {
		c.fail("The %s has %d characters. The limit is %d.", name, n, limit)
	}
}

func (c *checker) count(n int, name string, limit int) {
	if n > limit {
		c.fail("There are %d %s. The limit is %d.", n, name, limit)
	}
}

// version checks a set and version, which go together.
func (c *checker) version(set, version *string) {
	c.line(set, "set", maxName)
	c.line(version, "version", maxName)
	if (*set == "") != (*version == "") {
		c.fail("Give both a set and a version, or neither.")
	}
}

// labels returns the labels in lowercase, without blanks and duplicates.
func (c *checker) labels(labels []string) []string {
	tidy := []string{}
	for _, label := range labels {
		c.line(&label, "label", maxLabel)
		label = strings.ToLower(label)
		if label != "" && !slices.Contains(tidy, label) {
			tidy = append(tidy, label)
		}
	}
	c.count(len(tidy), "labels", maxLabels)
	return tidy
}

var slugPattern = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)

func (c *checker) slug(slug *string) {
	*slug = strings.TrimSpace(*slug)
	if !slugPattern.MatchString(*slug) {
		c.fail("A slug has 1 to 40 characters: a-z, 0-9 and -.")
	}
}

func (c *checker) status(s db.Status) {
	switch s {
	case db.StatusOpen, db.StatusInProgress, db.StatusBlocked, db.StatusReview, db.StatusClosed:
	default:
		c.fail("The status must be open, in_progress, blocked, review or closed.")
	}
}
