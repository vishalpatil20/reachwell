package store

import (
	"context"
	"database/sql"
	"strings"
)

// Contact represents a row in the contacts table.
type Contact struct {
	ID           int64
	ProspectID   int64
	Email        string
	Source       string
	Pattern      string
	PageURL      string
	IsPrimary    bool
	Verification string
	VerifyNote   string
	MXHost       string
	VerifiedAt   string
	CreatedAt    string
}

// InsertContact inserts a contact for a prospect, ignoring duplicates on (prospect_id, email).
func (s *Store) InsertContact(c Contact) (int64, bool, error) {
	email := strings.ToLower(strings.TrimSpace(c.Email))
	isPrimary := 0
	if c.IsPrimary {
		isPrimary = 1
	}
	ver := c.Verification
	if ver == "" {
		ver = "unverified"
	}
	res, err := s.db.Exec(`
		INSERT OR IGNORE INTO contacts (
			prospect_id, email, source, pattern, page_url, is_primary,
			verification, verify_note, mx_host, verified_at, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ProspectID, email, c.Source, c.Pattern, c.PageURL, isPrimary,
		ver, c.VerifyNote, c.MXHost, nullString(c.VerifiedAt), s.Now(),
	)
	if err != nil {
		return 0, false, err
	}
	aff, _ := res.RowsAffected()
	if aff == 0 {
		return 0, false, nil
	}
	id, err := res.LastInsertId()
	return id, true, err
}

// ListContactsByProspect returns all contacts for a prospect, primary first.
func (s *Store) ListContactsByProspect(prospectID int64) ([]Contact, error) {
	rows, err := s.db.Query(`
		SELECT id, prospect_id, email, source, pattern, page_url, is_primary,
		       verification, verify_note, mx_host, COALESCE(verified_at, ''), created_at
		FROM contacts
		WHERE prospect_id = ?
		ORDER BY is_primary DESC, id ASC`, prospectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanContacts(rows)
}

// ListUnverifiedContacts returns contacts in state 'unverified', oldest first, up to limit.
func (s *Store) ListUnverifiedContacts(limit int) ([]Contact, error) {
	rows, err := s.db.Query(`
		SELECT id, prospect_id, email, source, pattern, page_url, is_primary,
		       verification, verify_note, mx_host, COALESCE(verified_at, ''), created_at
		FROM contacts
		WHERE verification = 'unverified'
		ORDER BY id ASC
		LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanContacts(rows)
}

// GetPrimaryContact returns the primary contact for a prospect (or the first contact if none is marked primary).
func (s *Store) GetPrimaryContact(prospectID int64) (*Contact, error) {
	rows, err := s.db.Query(`
		SELECT id, prospect_id, email, source, pattern, page_url, is_primary,
		       verification, verify_note, mx_host, COALESCE(verified_at, ''), created_at
		FROM contacts
		WHERE prospect_id = ?
		ORDER BY is_primary DESC, id ASC
		LIMIT 1`, prospectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list, err := scanContacts(rows)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

// UpdateContactVerification records the verification result on a contact.
func (s *Store) UpdateContactVerification(contactID int64, verification, verifyNote, mxHost string) error {
	_, err := s.db.Exec(`
		UPDATE contacts
		SET verification = ?, verify_note = ?, mx_host = ?, verified_at = ?
		WHERE id = ?`,
		verification, verifyNote, mxHost, s.Now(), contactID,
	)
	return err
}

// RefreshProspectAfterVerification updates primary contact selection (for pattern
// contacts if needed) and sets the prospect state to 'verified' if any contact
// is valid, or 'no_valid_contact' if no unverified contacts remain and none is valid.
func (s *Store) RefreshProspectAfterVerification(prospectID int64) error {
	return s.Tx(context.Background(), func(tx *sql.Tx) error {
		rows, err := tx.Query(`
			SELECT id, source, is_primary, verification
			FROM contacts
			WHERE prospect_id = ?
			ORDER BY is_primary DESC, id ASC`, prospectID)
		if err != nil {
			return err
		}
		defer rows.Close()

		var validID int64
		var hasPrimary bool
		var hasPrimaryValid bool
		var hasUnverified bool
		var count int

		for rows.Next() {
			var id int64
			var source, ver string
			var isPrim int
			if err := rows.Scan(&id, &source, &isPrim, &ver); err != nil {
				return err
			}
			count++
			if isPrim == 1 {
				hasPrimary = true
				if ver == "valid" {
					hasPrimaryValid = true
				}
			}
			if ver == "valid" && validID == 0 {
				validID = id
			}
			if ver == "unverified" {
				hasUnverified = true
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if count == 0 {
			return nil
		}

		// Promote the first valid contact to primary if there is no primary or primary is not valid.
		if validID > 0 && (!hasPrimary || !hasPrimaryValid) {
			if _, err := tx.Exec(`UPDATE contacts SET is_primary = 0 WHERE prospect_id = ?`, prospectID); err != nil {
				return err
			}
			if _, err := tx.Exec(`UPDATE contacts SET is_primary = 1 WHERE id = ?`, validID); err != nil {
				return err
			}
		}

		var state string
		if validID > 0 {
			state = "verified"
		} else if !hasUnverified {
			state = "no_valid_contact"
		} else {
			return nil
		}

		_, err = tx.Exec(
			`UPDATE prospects SET state = ?, updated_at = ? WHERE id = ? AND state IN ('enriched', 'no_valid_contact', 'verified')`,
			state, s.Now(), prospectID,
		)
		return err
	})
}

// FindProspectByContactEmail finds a prospect ID by contact email (case-insensitive).
func (s *Store) FindProspectByContactEmail(email string) (int64, error) {
	var pid int64
	err := s.db.QueryRow(
		`SELECT prospect_id FROM contacts WHERE LOWER(email) = LOWER(?) LIMIT 1`,
		strings.TrimSpace(email),
	).Scan(&pid)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	return pid, err
}

func scanContacts(rows *sql.Rows) ([]Contact, error) {
	var out []Contact
	for rows.Next() {
		var c Contact
		var isPrim int
		if err := rows.Scan(
			&c.ID, &c.ProspectID, &c.Email, &c.Source, &c.Pattern, &c.PageURL, &isPrim,
			&c.Verification, &c.VerifyNote, &c.MXHost, &c.VerifiedAt, &c.CreatedAt,
		); err != nil {
			return nil, err
		}
		c.IsPrimary = isPrim == 1
		out = append(out, c)
	}
	return out, rows.Err()
}
