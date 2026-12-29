package store

import "database/sql"

// Evidence represents a row in the evidence table.
type Evidence struct {
	ID           int64
	ProspectID   int64
	Query        string
	Assistants   string
	Seen         bool
	Rivals       string
	PageURL      string
	Why          string
	AIShotPath   string
	PageShotPath string
	CapturedAt   string
}

// UpsertEvidence inserts or replaces the single evidence row for a prospect.
func (s *Store) UpsertEvidence(e Evidence) (int64, error) {
	seen := 0
	if e.Seen {
		seen = 1
	}
	now := s.Now()
	_, err := s.db.Exec(`
		INSERT INTO evidence (
			prospect_id, query, assistants, seen, rivals, page_url, why,
			ai_shot_path, page_shot_path, captured_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(prospect_id) DO UPDATE SET
			query = excluded.query,
			assistants = excluded.assistants,
			seen = excluded.seen,
			rivals = excluded.rivals,
			page_url = excluded.page_url,
			why = excluded.why,
			ai_shot_path = excluded.ai_shot_path,
			page_shot_path = excluded.page_shot_path,
			captured_at = excluded.captured_at`,
		e.ProspectID, e.Query, e.Assistants, seen, e.Rivals, e.PageURL, e.Why,
		e.AIShotPath, e.PageShotPath, now,
	)
	if err != nil {
		return 0, err
	}
	var id int64
	if err := s.db.QueryRow(`SELECT id FROM evidence WHERE prospect_id = ?`, e.ProspectID).Scan(&id); err != nil {
		return 0, err
	}
	return id, nil
}

// GetEvidenceByProspect fetches the evidence row for prospectID, or nil if absent.
func (s *Store) GetEvidenceByProspect(prospectID int64) (*Evidence, error) {
	var e Evidence
	var seen int
	err := s.db.QueryRow(`
		SELECT id, prospect_id, query, assistants, seen, rivals, page_url, why,
		       ai_shot_path, page_shot_path, captured_at
		FROM evidence
		WHERE prospect_id = ?`, prospectID,
	).Scan(
		&e.ID, &e.ProspectID, &e.Query, &e.Assistants, &seen, &e.Rivals, &e.PageURL, &e.Why,
		&e.AIShotPath, &e.PageShotPath, &e.CapturedAt,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	e.Seen = seen == 1
	return &e, nil
}
