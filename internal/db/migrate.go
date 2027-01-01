package db

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"time"
)

//go:embed migrations/0001_init.sql
var migration1 string

//go:embed migrations/0002_labels_assignee_history.sql
var migration2 string

//go:embed migrations/0003_per_project_issue_numbers.sql
var migration3 string

//go:embed migrations/0004_blocked_status.sql
var migration4 string

//go:embed migrations/0005_body_repo_events.sql
var migration5 string

//go:embed migrations/0006_review_session.sql
var migration6 string

// migrations are applied in order. Migration n is migrations[n-1] and leaves
// PRAGMA user_version at n. Never change one that has been released.
var migrations = []string{migration1, migration2, migration3, migration4, migration5, migration6}

// migrate applies the steps that the database at path doesn't have yet. They
// share one transaction, so after a failure the database is exactly as before,
// and the previous version of the program can still use it.
//
// The version is read, and the backup made, while the transaction holds the
// write lock. So nothing can change between the backup and the first step, and
// two programs starting together can't both apply a step.
func migrate(ctx context.Context, pool *sql.DB, path string, now func() time.Time, steps []string) error {
	conn, err := pool.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()

	// Disable foreign keys outside the transaction so table rebuilds (like
	// changing a CHECK constraint) don't cascade-delete referencing rows.
	// PRAGMA foreign_key_check verifies integrity before committing.
	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
		return fmt.Errorf("disable foreign keys for migration: %w", err)
	}
	defer func() {
		_, _ = conn.ExecContext(context.Background(), "PRAGMA foreign_keys = ON")
	}()

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var version, objects int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}
	if version > len(steps) {
		return fmt.Errorf("%w: it has version %d, but this program supports up to %d; use a newer build",
			ErrNewerSchema, version, len(steps))
	}
	if version == len(steps) {
		return nil
	}

	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM sqlite_schema").Scan(&objects); err != nil {
		return fmt.Errorf("read the schema: %w", err)
	}
	if objects > 0 { // A new database has nothing to lose.
		saved, err := backup(ctx, pool, path, version, now())
		if err != nil {
			return fmt.Errorf("the database was not upgraded, because backing it up failed: %w", err)
		}
		log.Printf("Upgrading the database from version %d to %d. A backup of the old one is in %s", version, len(steps), saved)
	}

	for n := version + 1; n <= len(steps); n++ {
		if _, err := tx.ExecContext(ctx, steps[n-1]); err != nil {
			return fmt.Errorf("migration %d: %w", n, err)
		}
	}
	rows, err := tx.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return fmt.Errorf("check foreign keys: %w", err)
	}
	broken := rows.Next()
	rows.Close()
	if broken {
		return errors.New("migration broke a foreign key")
	}
	// PRAGMA doesn't accept bound parameters.
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", len(steps))); err != nil {
		return fmt.Errorf("set schema version: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit the migrations: %w", err)
	}
	return nil
}

// backup saves a copy of the database beside it and returns the copy's path.
//
// Copying board.db alone would miss changes that are still in the -wal file.
// VACUUM INTO writes everything that is committed to one complete file. It
// can't run inside a transaction, so it uses another connection of the pool,
// which can read while migrate holds the write lock.
func backup(ctx context.Context, pool *sql.DB, path string, version int, at time.Time) (string, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	// The final name appears only when the copy is complete and on the disk.
	unfinished := path + ".backup.tmp"
	if err := os.Remove(unfinished); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	if _, err := pool.ExecContext(ctx, "VACUUM INTO ?", unfinished); err != nil {
		os.Remove(unfinished)
		return "", err
	}
	if err := flush(unfinished); err != nil {
		os.Remove(unfinished)
		return "", err
	}
	saved, err := freeName(fmt.Sprintf("%s.v%d-%s", path, version, at.Format("2006-01-02-150405")), ".backup")
	if err == nil {
		err = os.Rename(unfinished, saved)
	}
	if err != nil {
		os.Remove(unfinished)
		return "", err
	}
	return saved, nil
}

// flush makes sure that a file is on the disk and not only in Windows' cache.
func flush(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}

// freeName returns name+ext, with a number between them if that is taken,
// because renaming a file would replace an older backup.
func freeName(name, ext string) (string, error) {
	free := name + ext
	for n := 2; ; n++ {
		if _, err := os.Lstat(free); errors.Is(err, fs.ErrNotExist) {
			return free, nil
		} else if err != nil {
			return "", err
		}
		free = fmt.Sprintf("%s-%d%s", name, n, ext)
	}
}
