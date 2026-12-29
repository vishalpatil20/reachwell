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
	Mode       string // "template" or "llm"
	Model      string
	Grounding  string // "pass", "fail", "not_checked"
	Ungrounded string
	Words      int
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
	Clip     *Clip
}

// SaveNewDraft inserts a new draft row with revision = (latest revision + 1),
// sets state to 'pending', and moves the prospect to state 'drafted'.
func (s *Store) SaveNewDraft(d Draft) (*Draft, error) {
	now := s.Now()
	if d.Mode == "" {
		d.Mode = "template"
	}
	if d.Grounding == "" {
		d.Grounding = "not_checked"
	}
	var saved Draft
	err := s.Tx(context.Background(), func(tx *sql.Tx) error {
		var maxRev sql.NullInt64
		if err := tx.QueryRow(`SELECT MAX(revision) FROM drafts WHERE prospect_id = ?`, d.ProspectID).Scan(&maxRev); err != nil {
			return err
		}
		nextRev := 1
		if maxRev.Valid {
			nextRev = int(maxRev.Int64) + 1
		}
		res, err := tx.Exec(`
			INSERT INTO drafts (
				prospect_id, contact_id, revision, mode, model, grounding, ungrounded,
				words, subject, body, state, created_at, edited_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'pending', ?, ?)`,
			d.ProspectID, d.ContactID, nextRev, d.Mode, d.Model, d.Grounding, d.Ungrounded,
			d.Words, d.Subject, d.Body, now, nullString(d.EditedAt),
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
			now, d.ProspectID,
		); err != nil {
			return err
		}
		saved = d
		saved.ID = id
		saved.Revision = nextRev
		saved.State = "pending"
		saved.CreatedAt = now
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &saved, nil
}

// SaveEditedDraft inserts a new draft revision with edited_at set.
func (s *Store) SaveEditedDraft(prev Draft, subject, body string, words int, grounding string) (*Draft, error) {
	now := s.Now()
	prev.Subject = subject
	prev.Body = body
	prev.Words = words
	prev.Grounding = grounding
	prev.EditedAt = now
	return s.SaveNewDraft(prev)
}

// GetLatestDraft returns the highest-revision draft for prospectID, or nil.
func (s *Store) GetLatestDraft(prospectID int64) (*Draft, error) {
	var d Draft
	var editedAt, decidedAt sql.NullString
	err := s.db.QueryRow(`
		SELECT id, prospect_id, contact_id, revision, mode, model, grounding, ungrounded,
		       words, subject, body, state, created_at, edited_at, decided_at
		FROM drafts
		WHERE prospect_id = ?
		ORDER BY revision DESC, id DESC
		LIMIT 1`, prospectID,
	).Scan(
		&d.ID, &d.ProspectID, &d.ContactID, &d.Revision, &d.Mode, &d.Model,
		&d.Grounding, &d.Ungrounded, &d.Words, &d.Subject, &d.Body, &d.State,
		&d.CreatedAt, &editedAt, &decidedAt,
	)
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

// CountDraftsByGrounding returns a map of grounding status to count (latest draft per prospect).
func (s *Store) CountDraftsByGrounding() (map[string]int, error) {
	rows, err := s.db.Query(`SELECT grounding, COUNT(*) FROM drafts GROUP BY grounding`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var g string
		var n int
		if err := rows.Scan(&g, &n); err != nil {
			return nil, err
		}
		out[g] = n
	}
	return out, rows.Err()
}

// ListReviewQueue returns prospects in state 'drafted', oldest first.
func (s *Store) ListReviewQueue() ([]ReviewItem, error) {
	return s.listReviewItemsByStates([]string{"drafted"})
}

// ListReviewSummary returns prospects in state 'drafted' or 'approved', oldest first.
func (s *Store) ListReviewSummary() ([]ReviewItem, error) {
	return s.listReviewItemsByStates([]string{"drafted", "approved"})
}

func (s *Store) listReviewItemsByStates(states []string) ([]ReviewItem, error) {
	query := `
		SELECT p.id, p.business_id, p.state, p.note, p.created_at, p.updated_at,
		       b.id, b.name, b.category, b.area, b.address, b.website, b.website_host,
		       b.rating, b.review_count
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
		var rating sql.NullFloat64
		var revCount sql.NullInt64
		if err := rows.Scan(
			&pw.Prospect.ID, &pw.Prospect.BusinessID, &pw.Prospect.State, &pw.Prospect.Note,
			&pw.Prospect.CreatedAt, &pw.Prospect.UpdatedAt,
			&pw.Business.ID, &pw.Business.Name, &pw.Business.Category, &pw.Business.Area,
			&pw.Business.Address, &pw.Business.Website, &pw.Business.WebsiteHost,
			&rating, &revCount,
		); err != nil {
			return nil, err
		}
		if rating.Valid {
			v := rating.Float64
			pw.Business.Rating = &v
		}
		if revCount.Valid {
			v := int(revCount.Int64)
			pw.Business.ReviewCount = &v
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
		cl, err := s.GetLatestClip(pw.Prospect.ID)
		if err != nil {
			return nil, err
		}
		item := ReviewItem{
			Prospect: pw.Prospect,
			Business: pw.Business,
			Draft:    *d,
			Clip:     cl,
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
