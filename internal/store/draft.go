package store

import (
	"context"
	"database/sql"
)

// Draft represents a row in the drafts table.
type Draft struct {
	ID         int64
	ProspectID int64
	ContactID  int64
	Revision   int
	Subject    string
	Body       string
	State      string
	CreatedAt  string
	EditedAt   string
	DecidedAt  string
}

// ReviewItem bundles everything needed to render the review screen or --list.
type ReviewItem struct {
	Prospect Prospect
	Business Business
	Contact  Contact
	Evidence Evidence
	Draft    Draft
}

// CreateDraft inserts a new draft row in state 'pending' (revision 1) and
// moves the prospect to state 'drafted'.
func (s *Store) CreateDraft(prospectID, contactID int64, subject, body string) (*Draft, error) {
	now := s.Now()
	var d Draft
	err := s.Tx(context.Background(), func(tx *sql.Tx) error {
		res, err := tx.Exec(`
			INSERT INTO drafts (prospect_id, contact_id, revision, subject, body, state, created_at)
			VALUES (?, ?, 1, ?, ?, 'pending', ?)`,
			prospectID, contactID, subject, body, now,
		)
		if err != nil {
			return err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(
			`UPDATE prospects SET state = 'drafted', updated_at = ? WHERE id = ?`,
			now, prospectID,
		); err != nil {
			return err
		}
		d = Draft{
			ID:         id,
			ProspectID: prospectID,
			ContactID:  contactID,
			Revision:   1,
			Subject:    subject,
			Body:       body,
			State:      "pending",
			CreatedAt:  now,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &d, nil
}

// SaveEditedDraft inserts a new draft row with revision = prev.Revision + 1
// and edited_at set, keeping state 'pending'.
func (s *Store) SaveEditedDraft(prev Draft, subject, body string) (*Draft, error) {
	now := s.Now()
	nextRev := prev.Revision + 1
	res, err := s.db.Exec(`
		INSERT INTO drafts (prospect_id, contact_id, revision, subject, body, state, created_at, edited_at)
		VALUES (?, ?, ?, ?, ?, 'pending', ?, ?)`,
		prev.ProspectID, prev.ContactID, nextRev, subject, body, now, now,
	)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	return &Draft{
		ID:         id,
		ProspectID: prev.ProspectID,
		ContactID:  prev.ContactID,
		Revision:   nextRev,
		Subject:    subject,
		Body:       body,
		State:      "pending",
		CreatedAt:  now,
		EditedAt:   now,
	}, nil
}

// GetLatestDraft returns the highest-revision draft for prospectID, or nil.
func (s *Store) GetLatestDraft(prospectID int64) (*Draft, error) {
	var d Draft
	var editedAt, decidedAt sql.NullString
	err := s.db.QueryRow(`
		SELECT id, prospect_id, contact_id, revision, subject, body, state, created_at, edited_at, decided_at
		FROM drafts
		WHERE prospect_id = ?
		ORDER BY revision DESC, id DESC
		LIMIT 1`, prospectID,
	).Scan(&d.ID, &d.ProspectID, &d.ContactID, &d.Revision, &d.Subject, &d.Body, &d.State, &d.CreatedAt, &editedAt, &decidedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	d.EditedAt = editedAt.String
	d.DecidedAt = decidedAt.String
	return &d, nil
}

// DecideDraft transitions the draft and prospect to 'approved' or 'skipped'.
func (s *Store) DecideDraft(draftID, prospectID int64, state string) error {
	now := s.Now()
	return s.Tx(context.Background(), func(tx *sql.Tx) error {
		if _, err := tx.Exec(
			`UPDATE drafts SET state = ?, decided_at = ? WHERE id = ?`,
			state, now, draftID,
		); err != nil {
			return err
		}
		_, err := tx.Exec(
			`UPDATE prospects SET state = ?, updated_at = ? WHERE id = ?`,
			state, now, prospectID,
		)
		return err
	})
}

// ListReviewQueue returns prospects in state 'drafted', oldest first, with
// their latest draft, business, primary contact, and evidence.
func (s *Store) ListReviewQueue() ([]ReviewItem, error) {
	return s.listReviewItemsByStates([]string{"drafted"})
}

// ListReviewSummary returns prospects in state 'drafted' or 'approved', oldest first,
// for `review --list`.
func (s *Store) ListReviewSummary() ([]ReviewItem, error) {
	return s.listReviewItemsByStates([]string{"drafted", "approved"})
}

func (s *Store) listReviewItemsByStates(states []string) ([]ReviewItem, error) {
	query := `
		SELECT p.id, p.business_id, p.state, p.note, p.created_at, p.updated_at,
		       b.id, b.name, b.category, b.area, b.website, b.website_host
		FROM prospects p
		JOIN businesses b ON b.id = p.business_id
		WHERE p.state IN (`
	args := make([]any, 0, len(states))
	for i, st := range states {
		if i > 0 {
			query += ","
		}
		query += "?"
		args = append(args, st)
	}
	query += `) ORDER BY p.id ASC`

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var pws []ProspectWithBusiness
	for rows.Next() {
		var pw ProspectWithBusiness
		if err := rows.Scan(
			&pw.Prospect.ID, &pw.Prospect.BusinessID, &pw.Prospect.State, &pw.Prospect.Note,
			&pw.Prospect.CreatedAt, &pw.Prospect.UpdatedAt,
			&pw.Business.ID, &pw.Business.Name, &pw.Business.Category, &pw.Business.Area,
			&pw.Business.Website, &pw.Business.WebsiteHost,
		); err != nil {
			return nil, err
		}
		pws = append(pws, pw)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	var items []ReviewItem
	for _, pw := range pws {
		d, err := s.GetLatestDraft(pw.Prospect.ID)
		if err != nil {
			return nil, err
		}
		if d == nil {
			continue
		}
		c, err := s.GetPrimaryContact(pw.Prospect.ID)
		if err != nil {
			return nil, err
		}
		e, err := s.GetEvidenceByProspect(pw.Prospect.ID)
		if err != nil {
			return nil, err
		}
		item := ReviewItem{
			Prospect: pw.Prospect,
			Business: pw.Business,
			Draft:    *d,
		}
		if c != nil {
			item.Contact = *c
		}
		if e != nil {
			item.Evidence = *e
		}
		items = append(items, item)
	}
	return items, nil
}
