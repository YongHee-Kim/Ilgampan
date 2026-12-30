package db

import (
	"database/sql"
	"errors"
	"fmt"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// Errors that callers can test for with [errors.Is].
var (
	// ErrNotFound means that a row, or a row it must refer to, doesn't exist.
	ErrNotFound = errors.New("not found")
	// ErrConflict means that a unique value, such as a project slug, is already
	// in use.
	ErrConflict = errors.New("already exists")
	// ErrDuplicateVersion means that a comment would have two attachments with
	// the same set and version. It doesn't match ErrConflict.
	ErrDuplicateVersion = errors.New("two attachments have the same set and version")
	// ErrUnknownLabel means that an issue's project doesn't have a label.
	ErrUnknownLabel = errors.New("the project doesn't have this label")
	// ErrNotDraft means that an attachment can't be claimed because it isn't a
	// draft on the issue.
	ErrNotDraft = errors.New("not a draft on this issue")
	// ErrNewerSchema means that a later version of the program upgraded the
	// database.
	ErrNewerSchema = errors.New("the database was created by a newer version of the program")
)

// wrap adds context to err and translates SQLite's codes to this package's
// errors. It returns nil if err is nil.
func wrap(err error, format string, args ...any) error {
	if err == nil {
		return nil
	}
	context := fmt.Sprintf(format, args...)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%s: %w", context, ErrNotFound)
	}
	if sqliteErr, ok := errors.AsType[*sqlite.Error](err); ok {
		switch sqliteErr.Code() {
		case sqlite3.SQLITE_CONSTRAINT_UNIQUE, sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY:
			return fmt.Errorf("%s: %w: %w", context, ErrConflict, err)
		case sqlite3.SQLITE_CONSTRAINT_FOREIGNKEY:
			return fmt.Errorf("%s: %w: %w", context, ErrNotFound, err)
		}
	}
	return fmt.Errorf("%s: %w", context, err)
}

// wrapVersion is like wrap, for statements that can only break the rule that a
// version is unique within its comment and set.
func wrapVersion(err error, format string, args ...any) error {
	err = wrap(err, format, args...)
	if errors.Is(err, ErrConflict) {
		return fmt.Errorf(format+": %w", append(args, ErrDuplicateVersion)...)
	}
	return err
}

// isBusy reports whether err means that another connection holds a lock.
func isBusy(err error) bool {
	sqliteErr, ok := errors.AsType[*sqlite.Error](err)
	return ok && sqliteErr.Code()&0xff == sqlite3.SQLITE_BUSY // Drop the extended code.
}

// mustAffect returns ErrNotFound if a statement changed no rows.
func mustAffect(res sql.Result, err error, format string, args ...any) error {
	if err != nil {
		return wrap(err, format, args...)
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		err = sql.ErrNoRows
	}
	return wrap(err, format, args...)
}
