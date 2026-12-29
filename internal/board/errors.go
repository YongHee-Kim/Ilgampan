package board

import (
	"errors"
	"fmt"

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
// error that isn't an [*Error], that is KindInternal and a general message; the
// caller should then log err itself, which may contain paths or SQL.
func Explain(err error) (Kind, string) {
	if e, ok := errors.AsType[*Error](err); ok {
		return e.Kind, e.Message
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
