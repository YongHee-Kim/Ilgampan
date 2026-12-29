package db

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"
)

//go:embed migrations/0001_init.sql
var migration1 string

// migrations are applied in order. Migration n is migrations[n-1] and leaves
// PRAGMA user_version at n. Never change one that has been released.
var migrations = []string{migration1}

// migrate applies the steps that the database doesn't have yet, each in its own
// transaction.
func migrate(ctx context.Context, pool *sql.DB, steps []string) error {
	for {
		done, err := migrateNext(ctx, pool, steps)
		if done || err != nil {
			return err
		}
	}
}

// migrateNext applies at most one step. It reads the version inside the write
// transaction, so two programs starting together can't both apply a step.
func migrateNext(ctx context.Context, pool *sql.DB, steps []string) (done bool, err error) {
	tx, err := pool.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()

	var version int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return false, fmt.Errorf("read schema version: %w", err)
	}
	if version > len(steps) {
		return false, fmt.Errorf("%w: it has version %d, but this program supports up to %d; use a newer build",
			ErrNewerSchema, version, len(steps))
	}
	if version == len(steps) {
		return true, nil
	}

	if _, err := tx.ExecContext(ctx, steps[version]); err != nil {
		return false, fmt.Errorf("migration %d: %w", version+1, err)
	}
	// PRAGMA doesn't accept bound parameters.
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", version+1)); err != nil {
		return false, fmt.Errorf("migration %d: set schema version: %w", version+1, err)
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("migration %d: %w", version+1, err)
	}
	return false, nil
}
