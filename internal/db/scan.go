package db

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

// timeLayout is ISO-8601 in UTC with whole seconds, as in the API contract. All
// values have the same length, so text order is time order.
const timeLayout = "2006-01-02T15:04:05Z"

func formatTime(t time.Time) string {
	return t.UTC().Format(timeLayout)
}

// timeColumn scans a stored timestamp into a time.Time.
type timeColumn struct{ dst *time.Time }

// Scan implements [sql.Scanner].
func (c timeColumn) Scan(src any) error {
	text, ok := src.(string)
	if !ok {
		return fmt.Errorf("timestamp is %T, not text", src)
	}
	t, err := time.Parse(timeLayout, text)
	*c.dst = t
	return err
}

// optionalTime is like timeColumn, for a column that is empty if there is no
// time. That becomes the zero time.
type optionalTime struct{ dst *time.Time }

// Scan implements [sql.Scanner].
func (c optionalTime) Scan(src any) error {
	if src == "" {
		*c.dst = time.Time{}
		return nil
	}
	return timeColumn{c.dst}.Scan(src)
}

// listColumn scans a JSON array into a slice that is never nil.
type listColumn[T any] struct{ dst *[]T }

// Scan implements [sql.Scanner].
func (c listColumn[T]) Scan(src any) error {
	text, ok := src.(string)
	if !ok {
		return fmt.Errorf("list is %T, not text", src)
	}
	list := []T{}
	if err := json.Unmarshal([]byte(text), &list); err != nil {
		return err
	}
	*c.dst = list
	return nil
}

// jsonArray encodes a list for a JSON column, or for json_each in a query. A
// nil list becomes [].
func jsonArray[T any](list []T) (string, error) {
	if list == nil {
		return "[]", nil
	}
	b, err := json.Marshal(list)
	return string(b), err
}

// row is implemented by *sql.Row and *sql.Rows.
type row interface {
	Scan(dst ...any) error
}

// collect scans and closes rows. It takes the results of QueryContext directly,
// and returns an empty slice, not nil, if there are no rows.
func collect[T any](rows *sql.Rows, err error, scan func(row) (T, error)) ([]T, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []T{}
	for rows.Next() {
		item, err := scan(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, item)
	}
	return list, rows.Err()
}

func scanID(r row) (int64, error) {
	var id int64
	err := r.Scan(&id)
	return id, err
}
