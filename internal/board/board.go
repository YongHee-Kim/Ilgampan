// Package board holds every rule of the review board: who may change what, how
// statuses move, what input is valid, and how media files are stored.
//
// The REST and MCP layers call it and only translate. The method decides who is
// writing: methods that start with Agent write as an agent, and all others
// write as the user. Every error meant for the caller is an [*Error]; use
// [Explain] to turn any error into a kind and a message that is safe to show.
//
// Reading types and constants from internal/db is fine for the layers. Writing
// through it isn't, because that would skip the rules and the events.
package board

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"ilgampan/internal/db"
	"ilgampan/internal/events"
)

// Config is what a board is built from. All fields are required.
type Config struct {
	DB           *db.DB
	Events       *events.Hub
	DataDir      string           // Media is stored in its "media" folder.
	MaxFileBytes int64            // Largest size of one file.
	Now          func() time.Time // Use the same clock as for the database.
}

// Board applies the rules. It is safe for concurrent use.
type Board struct {
	db       *db.DB
	events   *events.Hub
	now      func() time.Time
	maxBytes int64

	dataDir  string   // Absolute path of data
	mediaDir string   // Absolute path of media
	lock     *os.File // Held until Close, so that no other board uses dataDir
	data     *os.Root // Only used to move files from media to orphans
	media    *os.Root // Every file the board writes or serves is opened here

	// filing is held while attachment rows are added and their files moved into
	// place, until a failure has been undone. SQLite gives the ids of a rolled
	// back transaction out again, so without this, undoing one could delete the
	// file that the next one just stored under the same id.
	filing sync.Mutex

	// afterCheck runs between checking an agent's files and copying them, so
	// that tests can change a file in between. Nil outside tests.
	afterCheck func()
}

// Open creates the media folder if needed and tidies it. It removes unfinished
// uploads and drafts older than 24 hours, and moves files without a record to
// the orphans folder.
//
// Only one board can use a data folder at a time. If another one does, even in
// another process, Open fails at once with an [*Error] of KindConflict and
// changes nothing.
func Open(ctx context.Context, c Config) (_ *Board, err error) {
	if c.DB == nil || c.Events == nil || c.DataDir == "" || c.MaxFileBytes <= 0 || c.Now == nil {
		return nil, errors.New("board: incomplete configuration")
	}
	dataDir, err := filepath.Abs(c.DataDir)
	if err != nil {
		return nil, fmt.Errorf("resolve the data folder: %w", err)
	}
	b := &Board{
		db: c.DB, events: c.Events, now: c.Now, maxBytes: c.MaxFileBytes,
		dataDir: dataDir, mediaDir: filepath.Join(dataDir, mediaFolder),
	}
	defer func() {
		if err != nil {
			b.Close()
		}
	}()
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("create the data folder: %w", err)
	}
	// Nothing else in the folder may be touched before this.
	b.lock, err = lockFile(filepath.Join(dataDir, "board.lock"))
	if errors.Is(err, errLocked) {
		return nil, problem(KindConflict, err, "Another copy of the board is already using the data folder %s.", dataDir)
	}
	if err != nil {
		return nil, fmt.Errorf("lock the data folder: %w", err)
	}
	if err := os.MkdirAll(b.mediaDir, 0o755); err != nil {
		return nil, fmt.Errorf("create the media folder: %w", err)
	}
	if b.data, err = os.OpenRoot(dataDir); err != nil {
		return nil, fmt.Errorf("open the data folder: %w", err)
	}
	if b.media, err = os.OpenRoot(b.mediaDir); err != nil {
		return nil, fmt.Errorf("open the media folder: %w", err)
	}
	if err := b.cleanUp(ctx); err != nil {
		return nil, fmt.Errorf("clean up the media folder: %w", err)
	}
	return b, nil
}

// Close releases the data folder, so that another board can use it. It doesn't
// close the database or the hub.
func (b *Board) Close() error {
	var errs []error
	if b.media != nil {
		errs = append(errs, b.media.Close())
	}
	if b.data != nil {
		errs = append(errs, b.data.Close())
	}
	if b.lock != nil {
		errs = append(errs, b.lock.Close()) // Last, when nothing is in use any more.
	}
	return errors.Join(errs...)
}

// The helpers below publish an event. Call them only after a commit.

func (b *Board) projectChanged(id int64) {
	b.events.Publish(events.Event{Name: events.ProjectChanged, ProjectID: id})
}

func (b *Board) issueChanged(i db.IssueSummary) {
	b.events.Publish(events.Event{Name: events.IssueChanged, ProjectID: i.ProjectID, IssueID: i.ID})
}

func (b *Board) commentCreated(i db.IssueSummary, kind db.CommentKind) {
	b.events.Publish(events.Event{Name: events.CommentCreated, ProjectID: i.ProjectID, IssueID: i.ID, Kind: string(kind)})
}

func (b *Board) attachmentCreated(i db.IssueSummary) {
	b.events.Publish(events.Event{Name: events.AttachmentCreated, ProjectID: i.ProjectID, IssueID: i.ID})
}
