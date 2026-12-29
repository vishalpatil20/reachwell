package store

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// Store wraps the SQLite database connection and timezone for timestamps.
type Store struct {
	db  *sql.DB
	loc *time.Location
}

// Open opens the SQLite database at dbPath with WAL, busy_timeout, and foreign_keys
// pragmas in the DSN, then runs forward-only migrations.
func Open(dbPath string, loc *time.Location) (*Store, error) {
	if loc == nil {
		loc = time.UTC
	}
	if dir := filepath.Dir(dbPath); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create db directory: %w", err)
		}
	}

	dsn := buildDSN(dbPath)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	// SQLite handles a single writer cleanly; keep one connection in the pool
	// to avoid lock contention in this single-user CLI.
	db.SetMaxOpenConns(1)

	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}

	s := &Store{db: db, loc: loc}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate sqlite: %w", err)
	}
	return s, nil
}

func buildDSN(dbPath string) string {
	// Convert Windows backslashes if any for file: URI safety.
	p := filepath.ToSlash(dbPath)
	if strings.Contains(p, "?") || strings.Contains(p, "#") {
		p = url.PathEscape(p)
	}
	return fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)", p)
}

// Close closes the underlying database connection.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// DB exposes the underlying *sql.DB for low-level queries or tests.
func (s *Store) DB() *sql.DB {
	return s.db
}

// Now returns the current time formatted as RFC3339 in the configured timezone.
func (s *Store) Now() string {
	return time.Now().In(s.loc).Format(time.RFC3339)
}

// FormatTime formats t as RFC3339 in the configured timezone.
func (s *Store) FormatTime(t time.Time) string {
	return t.In(s.loc).Format(time.RFC3339)
}

// FormatDate formats t as YYYY-MM-DD in the configured timezone.
func (s *Store) FormatDate(t time.Time) string {
	return t.In(s.loc).Format("2006-01-02")
}

// Tx executes fn inside a database transaction.
func (s *Store) Tx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// SchemaVersion returns the highest applied migration version.
func (s *Store) SchemaVersion() (int, error) {
	var v sql.NullInt64
	err := s.db.QueryRow(`SELECT MAX(version) FROM schema_migrations`).Scan(&v)
	if err != nil {
		return 0, err
	}
	if !v.Valid {
		return 0, nil
	}
	return int(v.Int64), nil
}
