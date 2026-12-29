package store

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"
	"strings"
)

//go:embed schema.sql
var schemaV1 string

const currentSchemaVersion = 1

func (s *Store) migrate() error {
	// Strip PRAGMA lines before executing inside the transaction, since
	// journal_mode and foreign_keys are already set via the DSN pragmas.
	var ddlLines []string
	for _, line := range strings.Split(schemaV1, "\n") {
		if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(line)), "PRAGMA ") {
			continue
		}
		ddlLines = append(ddlLines, line)
	}
	ddl := strings.Join(ddlLines, "\n")

	return s.Tx(context.Background(), func(tx *sql.Tx) error {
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

		if _, err := tx.Exec(ddl); err != nil {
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
