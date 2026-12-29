package store

import "database/sql"

// Run records one execution of a command that touched external state.
type Run struct {
	ID        int64
	Kind      string
	StartedAt string
	EndedAt   string
	Args      string
	Counts    string
}

// StartRun inserts a new run row and returns its ID.
func (s *Store) StartRun(kind, args string) (int64, error) {
	res, err := s.db.Exec(
		`INSERT INTO runs (kind, started_at, args) VALUES (?, ?, ?)`,
		kind, s.Now(), args,
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// FinishRun records ended_at and counts on an existing run.
func (s *Store) FinishRun(id int64, counts string) error {
	_, err := s.db.Exec(
		`UPDATE runs SET ended_at = ?, counts = ? WHERE id = ?`,
		s.Now(), counts, id,
	)
	return err
}

// LastRunByKind returns the most recent run for kind, or nil if none exists.
func (s *Store) LastRunByKind(kind string) (*Run, error) {
	var r Run
	var endedAt sql.NullString
	err := s.db.QueryRow(
		`SELECT id, kind, started_at, ended_at, args, counts FROM runs WHERE kind = ? ORDER BY id DESC LIMIT 1`,
		kind,
	).Scan(&r.ID, &r.Kind, &r.StartedAt, &endedAt, &r.Args, &r.Counts)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	r.EndedAt = endedAt.String
	return &r, nil
}
