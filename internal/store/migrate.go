package store

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"
)

//go:embed schema.sql
var schemaV1 string

const currentSchemaVersion = 1

func (s *Store) migrate() error {
	return s.Tx(context.Background(), func(tx *sql.Tx) error {
		// Ensure schema_migrations exists so we can check the current version.
		if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
			version    INTEGER PRIMARY KEY,
			applied_at TEXT NOT NULL
		)`); err != nil {
			return fmt.Errorf("ensure schema_migrations: %w", err)
		}

		var version sql.NullInt64
		if err := tx.QueryRow(`SELECT MAX(version) FROM schema_migrations`).Scan(&version); err != nil {
			return fmt.Errorf("read schema version: %w", err)
		}
		if version.Valid && int(version.Int64) >= currentSchemaVersion {
			return nil
		}

		if _, err := tx.Exec(schemaV1); err != nil {
			return fmt.Errorf("apply schema v1: %w", err)
		}
		if _, err := tx.Exec(
			`INSERT OR IGNORE INTO schema_migrations (version, applied_at) VALUES (?, ?)`,
			currentSchemaVersion, s.Now(),
		); err != nil {
			return fmt.Errorf("record schema v1: %w", err)
		}
		return nil
	})
}
