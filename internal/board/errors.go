package board

import (
	"context"
	"errors"
	"fmt"
	"syscall"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"ilgampan/internal/db"
)

// Kind tells what went wrong, so that a layer can choose its answer.
type Kind int

// The kinds of error, with the HTTP status each one stands for.
const (
	KindInternal Kind = iota // 500: a fault in the board, not in the request
	KindInvalid              // 400
	KindNotFound             // 404
	KindConflict             // 409: out of date, or already in use
	KindTooLarge             // 413
)

// Error is a problem that the user or agent can act on. Its message is plain
// English and safe to show.
type Error struct {
	Kind    Kind
	Message string
	cause   error // For logs. May contain paths or SQL.
}

// Error returns the message only, never the cause.
func (e *Error) Error() string { return e.Message }

// Unwrap returns the underlying error, if there is one.
func (e *Error) Unwrap() error { return e.cause }

// Explain returns the kind of err and a message that is safe to show. For any
// error that isn't an [*Error], that is KindInternal: a full disk or a data
// folder that can't be written is named, and anything else gets a general
// message. The caller should then log err itself, which may contain paths or
// SQL.
func Explain(err error) (Kind, string) {
	if e, ok := errors.AsType[*Error](err); ok {
		return e.Kind, e.Message
	}
	if e, ok := errors.AsType[*dataError](err); ok {
		if message := e.message(); message != "" {
			return KindInternal, message
		}
	}
	return KindInternal, "Something went wrong in the board. Its log has the details."
}

func problem(kind Kind, cause error, format string, args ...any) error {
	return &Error{Kind: kind, Message: fmt.Sprintf(format, args...), cause: cause}
}

func invalid(format string, args ...any) error {
	return problem(KindInvalid, nil, format, args...)
}

// orNotFound explains err if it means that a row doesn't exist, and otherwise
// returns it unchanged.
func orNotFound(err error, format string, args ...any) error {
	if errors.Is(err, db.ErrNotFound) {
		return problem(KindNotFound, err, format, args...)
	}
	return err
}

// update is db.Update for the board's own writes.
func (b *Board) update(ctx context.Context, fn func(*db.Writer) error) error {
	return b.inDataFolder(b.db.Update(ctx, fn))
}

// dataError is a failed write, with the data folder that it was for.
type dataError struct {
	error
	dir string
}

func (e *dataError) Unwrap() error { return e.error }

// inDataFolder notes the data folder on a failed write, so that [Explain] can
// name it. It returns nil if err is nil.
func (b *Board) inDataFolder(err error) error {
	if err == nil {
		return nil
	}
	return &dataError{err, b.dataDir}
}

// Windows error codes that the syscall package doesn't name.
const (
	errorWriteProtect   = syscall.Errno(19)
	errorHandleDiskFull = syscall.Errno(39)
	errorDiskFull       = syscall.Errno(112)
	errorDiskQuota      = syscall.Errno(1295)
)

// message names what stops the board from saving, or is empty if it isn't one of
// the causes that the user can put right.
func (e *dataError) message() string {
	// A failure of the source, such as an agent's file, says nothing about the
	// data folder.
	if _, ok := errors.AsType[readError](e.error); ok {
		return ""
	}
	code := 0
	if s, ok := errors.AsType[*sqlite.Error](e.error); ok {
		code = s.Code() & 0xff // Drop the extended code.
	}
	switch {
	case code == sqlite3.SQLITE_FULL || isAny(e.error, errorDiskFull, errorHandleDiskFull, errorDiskQuota):
		return fmt.Sprintf("The disk is full, so nothing was saved. Free some space on the drive of the data folder %s, then try again.", e.dir)
	case code == sqlite3.SQLITE_READONLY || code == sqlite3.SQLITE_PERM || isAny(e.error, syscall.ERROR_ACCESS_DENIED, errorWriteProtect):
		return fmt.Sprintf("The board can't write to its data folder %s, so nothing was saved. Check that the folder and its files aren't read-only.", e.dir)
	}
	return ""
}

func isAny(err error, codes ...syscall.Errno) bool {
	for _, code := range codes {
		if errors.Is(err, code) {
			return true
		}
	}
	return false
}
