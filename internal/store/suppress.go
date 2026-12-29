package store

import "strings"

// Suppression represents a row in the suppressions table.
type Suppression struct {
	ID        int64
	Email     string
	Reason    string
	Note      string
	CreatedAt string
}

// AddSuppression adds an email (or domain) to the suppression list.
// There is intentionally no delete or update path.
func (s *Store) AddSuppression(email, reason, note string) (bool, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if reason == "" {
		reason = "manual"
	}
	res, err := s.db.Exec(
		`INSERT OR IGNORE INTO suppressions (email, reason, note, created_at) VALUES (?, ?, ?, ?)`,
		email, reason, note, s.Now(),
	)
	if err != nil {
		return false, err
	}
	aff, _ := res.RowsAffected()
	return aff > 0, nil
}

// IsSuppressed returns true if either the exact email address or its domain
// is present in the suppressions table.
func (s *Store) IsSuppressed(email string) (bool, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return false, nil
	}
	domain := ""
	if at := strings.LastIndex(email, "@"); at >= 0 && at+1 < len(email) {
		domain = email[at+1:]
	}
	var count int
	if domain != "" {
		err := s.db.QueryRow(
			`SELECT COUNT(*) FROM suppressions WHERE LOWER(email) = ? OR LOWER(email) = ? OR LOWER(email) = ?`,
			email, domain, "@"+domain,
		).Scan(&count)
		return count > 0, err
	}
	err := s.db.QueryRow(`SELECT COUNT(*) FROM suppressions WHERE LOWER(email) = ?`, email).Scan(&count)
	return count > 0, err
}
