// Package db is the board's storage layer. It stores and reads projects,
// issues, comments, checklists and attachment records in SQLite.
//
// It doesn't decide status changes or who may do what; that belongs to
// internal/board. It doesn't touch media files either.
//
// Reads are methods of [Reader] and writes are methods of [Writer]. [DB] has
// both, and [DB.View] and [DB.Update] pass the same types to their callbacks,
// so a query is written the same way inside and outside a transaction.
package db

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // Registers the "sqlite" driver.
)

// DB is an open board database. It is safe for concurrent use.
//
// Each method called directly on a DB is atomic on its own. Use [DB.Update] to
// make several writes atomic, and [DB.View] to make several reads consistent.
type DB struct {
	*Writer
}

// Reader holds the read queries. They never take SQLite's write lock.
type Reader struct {
	q querier
}

// Writer holds the write queries, and the read queries through [Reader].
type Writer struct {
	*Reader
	now  func() time.Time
	pool *sql.DB // nil inside a transaction
}

// querier is implemented by *sql.DB and *sql.Tx.
type querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Open opens the database file at path, creating it if needed, and applies any
// missing migrations. Before it upgrades an existing database, it saves a backup
// beside it and logs where. The folder must already exist, and the caller must
// make sure that no other program is using it. The now function supplies the
// timestamps; pass [time.Now] outside tests.
//
// It returns an error matching [ErrNewerSchema] if a later version of the
// program has already upgraded the file.
func Open(ctx context.Context, path string, now func() time.Time) (*DB, error) {
	dsn, err := dataSource(path)
	if err != nil {
		return nil, err
	}
	pool, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open database %s: %w", path, err)
	}
	err = connect(ctx, pool)
	if err == nil {
		err = migrate(ctx, pool, path, now, migrations)
	}
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("open database %s: %w", path, err)
	}
	return &DB{&Writer{Reader: &Reader{q: pool}, now: now, pool: pool}}, nil
}

// connect makes the first connection, which switches a new file to WAL mode.
// SQLite doesn't apply busy_timeout to that switch, so if another program is
// creating the same file, retry for a similar time. Later connections find the
// file already in WAL mode.
func connect(ctx context.Context, pool *sql.DB) error {
	deadline := time.Now().Add(5 * time.Second)
	for {
		err := pool.PingContext(ctx)
		if err == nil || !isBusy(err) || time.Now().After(deadline) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// Close closes every connection.
func (d *DB) Close() error {
	return d.pool.Close()
}

// Update runs fn in a write transaction. It commits if fn returns nil and
// otherwise rolls back and returns fn's error unchanged.
//
// The transaction takes the write lock at the start, so keep fn short. Inside
// fn, use only the Writer it receives: a write through the DB would wait for a
// lock that fn itself holds.
func (d *DB) Update(ctx context.Context, fn func(*Writer) error) error {
	return d.atomic(ctx, fn)
}

// View runs fn against a single snapshot of the database. It takes no write
// lock, so it neither blocks writers nor waits for them.
func (d *DB) View(ctx context.Context, fn func(*Reader) error) error {
	// The driver applies _txlock only to transactions that aren't read-only.
	tx, err := d.pool.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return fmt.Errorf("begin read: %w", err)
	}
	defer tx.Rollback()
	return fn(&Reader{q: tx})
}

// BackupTo writes a consistent standalone snapshot of the live database to
// destPath using SQLite's VACUUM INTO (safe while the board is running).
func (d *DB) BackupTo(ctx context.Context, destPath string) error {
	abs, err := filepath.Abs(destPath)
	if err != nil {
		return fmt.Errorf("resolve backup path: %w", err)
	}
	if _, err := d.pool.ExecContext(ctx, "VACUUM INTO ?", abs); err != nil {
		return fmt.Errorf("vacuum into %s: %w", abs, err)
	}
	return nil
}

// atomic runs fn in the current transaction, or in a new one if there is none.
func (w *Writer) atomic(ctx context.Context, fn func(*Writer) error) error {
	if w.pool == nil {
		return fn(w)
	}
	tx, err := w.pool.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin write: %w", err)
	}
	defer tx.Rollback() // Does nothing after a commit.
	if err := fn(&Writer{Reader: &Reader{q: tx}, now: w.now}); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// dataSource builds the driver's connection string. The settings are part of
// it so that they apply to every connection in the pool.
func dataSource(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolve database path %q: %w", path, err)
	}
	// A file: URI lets us percent-encode characters such as '?', '#' and '%',
	// which would otherwise end the path or be decoded.
	uriPath := filepath.ToSlash(abs)
	if !strings.HasPrefix(uriPath, "/") {
		uriPath = "/" + uriPath // C:/x becomes file:///C:/x
	}
	settings := url.Values{
		"_pragma": {
			"busy_timeout(5000)",
			"foreign_keys(1)",
			"journal_mode(WAL)",
			"synchronous(NORMAL)",
		},
		"_txlock": {"immediate"},
		// Without this, failing to open a file is reported as "out of memory".
		"_error_rc": {"1"},
	}
	uri := url.URL{Scheme: "file", Path: uriPath, RawQuery: settings.Encode()}
	return uri.String(), nil
}
