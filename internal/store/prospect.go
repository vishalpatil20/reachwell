package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// Business represents a row in the businesses table.
type Business struct {
	ID          int64
	PlaceID     string
	DataID      string
	CID         string
	Name        string
	Category    string
	Area        string
	Address     string
	Phone       string
	Website     string
	WebsiteHost string
	Rating      *float64
	ReviewCount *int
	Latitude    *float64
	Longitude   *float64
	RunID       *int64
	CreatedAt   string
	UpdatedAt   string
}

// Prospect represents a row in the prospects table.
type Prospect struct {
	ID         int64
	BusinessID int64
	State      string
	Note       string
	CreatedAt  string
	UpdatedAt  string
}

// ProspectWithBusiness joins a prospect with its business record.
type ProspectWithBusiness struct {
	Prospect Prospect
	Business Business
}

// UpsertResult describes what UpsertBusinessAndProspect did.
type UpsertResult struct {
	BusinessID      int64
	BusinessCreated bool
	ProspectID      int64
	ProspectCreated bool
}

func nullString(s string) sql.NullString {
	s = strings.TrimSpace(s)
	if s == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: s, Valid: true}
}

// UpsertBusinessAndProspect inserts or updates a business matched by place_id,
// data_id, cid, or (name, website_host). If createProspect is true and the
// business has a non-empty website and no prospect yet, a prospect in state 'new'
// is created.
func (s *Store) UpsertBusinessAndProspect(b Business, createProspect bool) (UpsertResult, error) {
	var res UpsertResult
	now := s.Now()

	err := s.Tx(context.Background(), func(tx *sql.Tx) error {
		existingID, err := findBusinessTx(tx, b)
		if err != nil {
			return err
		}

		if existingID > 0 {
			res.BusinessID = existingID
			_, err = tx.Exec(`
				UPDATE businesses
				SET place_id = COALESCE(NULLIF(?, ''), place_id),
				    data_id = COALESCE(NULLIF(?, ''), data_id),
				    cid = COALESCE(NULLIF(?, ''), cid),
				    name = ?,
				    category = CASE WHEN ? != '' THEN ? ELSE category END,
				    area = CASE WHEN ? != '' THEN ? ELSE area END,
				    address = CASE WHEN ? != '' THEN ? ELSE address END,
				    phone = CASE WHEN ? != '' THEN ? ELSE phone END,
				    website = CASE WHEN ? != '' THEN ? ELSE website END,
				    website_host = CASE WHEN ? != '' THEN ? ELSE website_host END,
				    rating = COALESCE(?, rating),
				    review_count = COALESCE(?, review_count),
				    latitude = COALESCE(?, latitude),
				    longitude = COALESCE(?, longitude),
				    updated_at = ?
				WHERE id = ?`,
				b.PlaceID, b.DataID, b.CID,
				b.Name,
				b.Category, b.Category,
				b.Area, b.Area,
				b.Address, b.Address,
				b.Phone, b.Phone,
				b.Website, b.Website,
				b.WebsiteHost, b.WebsiteHost,
				b.Rating, b.ReviewCount, b.Latitude, b.Longitude,
				now, existingID,
			)
			if err != nil {
				return fmt.Errorf("update business: %w", err)
			}
		} else {
			r, err := tx.Exec(`
				INSERT INTO businesses (
					place_id, data_id, cid, name, category, area, address, phone,
					website, website_host, rating, review_count, latitude, longitude,
					run_id, created_at, updated_at
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				nullString(b.PlaceID), nullString(b.DataID), nullString(b.CID),
				b.Name, b.Category, b.Area, b.Address, b.Phone,
				b.Website, b.WebsiteHost, b.Rating, b.ReviewCount, b.Latitude, b.Longitude,
				b.RunID, now, now,
			)
			if err != nil {
				return fmt.Errorf("insert business: %w", err)
			}
			id, err := r.LastInsertId()
			if err != nil {
				return err
			}
			res.BusinessID = id
			res.BusinessCreated = true
		}

		// Check if a prospect already exists for this business.
		var existingProspectID int64
		err = tx.QueryRow(`SELECT id FROM prospects WHERE business_id = ?`, res.BusinessID).Scan(&existingProspectID)
		if err == nil {
			res.ProspectID = existingProspectID
			return nil
		}
		if err != sql.ErrNoRows {
			return err
		}

		if createProspect && strings.TrimSpace(b.Website) != "" {
			r, err := tx.Exec(
				`INSERT INTO prospects (business_id, state, note, created_at, updated_at) VALUES (?, 'new', '', ?, ?)`,
				res.BusinessID, now, now,
			)
			if err != nil {
				return fmt.Errorf("insert prospect: %w", err)
			}
			pid, err := r.LastInsertId()
			if err != nil {
				return err
			}
			res.ProspectID = pid
			res.ProspectCreated = true
		}
		return nil
	})
	return res, err
}

func findBusinessTx(tx *sql.Tx, b Business) (int64, error) {
	var id int64
	if strings.TrimSpace(b.PlaceID) != "" {
		err := tx.QueryRow(`SELECT id FROM businesses WHERE place_id = ?`, b.PlaceID).Scan(&id)
		if err == nil {
			return id, nil
		}
		if err != sql.ErrNoRows {
			return 0, err
		}
	}
	if strings.TrimSpace(b.DataID) != "" {
		err := tx.QueryRow(`SELECT id FROM businesses WHERE data_id = ?`, b.DataID).Scan(&id)
		if err == nil {
			return id, nil
		}
		if err != sql.ErrNoRows {
			return 0, err
		}
	}
	if strings.TrimSpace(b.CID) != "" {
		err := tx.QueryRow(`SELECT id FROM businesses WHERE cid = ?`, b.CID).Scan(&id)
		if err == nil {
			return id, nil
		}
		if err != sql.ErrNoRows {
			return 0, err
		}
	}
	if strings.TrimSpace(b.Name) != "" && strings.TrimSpace(b.WebsiteHost) != "" {
		err := tx.QueryRow(`SELECT id FROM businesses WHERE name = ? AND website_host = ?`, b.Name, b.WebsiteHost).Scan(&id)
		if err == nil {
			return id, nil
		}
		if err != sql.ErrNoRows {
			return 0, err
		}
	}
	return 0, nil
}

// GetProspectWithBusiness fetches a prospect and its business by prospect ID.
func (s *Store) GetProspectWithBusiness(prospectID int64) (*ProspectWithBusiness, error) {
	row := s.db.QueryRow(`
		SELECT p.id, p.business_id, p.state, p.note, p.created_at, p.updated_at,
		       b.id, COALESCE(b.place_id, ''), COALESCE(b.data_id, ''), COALESCE(b.cid, ''),
		       b.name, b.category, b.area, b.address, b.phone, b.website, b.website_host,
		       b.rating, b.review_count, b.latitude, b.longitude, b.run_id, b.created_at, b.updated_at
		FROM prospects p
		JOIN businesses b ON b.id = p.business_id
		WHERE p.id = ?`, prospectID)

	var pw ProspectWithBusiness
	var rating, lat, lon sql.NullFloat64
	var revCount, runID sql.NullInt64
	err := row.Scan(
		&pw.Prospect.ID, &pw.Prospect.BusinessID, &pw.Prospect.State, &pw.Prospect.Note,
		&pw.Prospect.CreatedAt, &pw.Prospect.UpdatedAt,
		&pw.Business.ID, &pw.Business.PlaceID, &pw.Business.DataID, &pw.Business.CID,
		&pw.Business.Name, &pw.Business.Category, &pw.Business.Area, &pw.Business.Address,
		&pw.Business.Phone, &pw.Business.Website, &pw.Business.WebsiteHost,
		&rating, &revCount, &lat, &lon, &runID, &pw.Business.CreatedAt, &pw.Business.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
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
	if lat.Valid {
		v := lat.Float64
		pw.Business.Latitude = &v
	}
	if lon.Valid {
		v := lon.Float64
		pw.Business.Longitude = &v
	}
	if runID.Valid {
		v := runID.Int64
		pw.Business.RunID = &v
	}
	return &pw, nil
}

// ListEnrichableProspects returns prospects in state 'new' (or 'enrich_failed'
// older than cutoffRFC3339) that have a non-empty website, oldest first.
func (s *Store) ListEnrichableProspects(cutoffRFC3339 string, limit int) ([]ProspectWithBusiness, error) {
	rows, err := s.db.Query(`
		SELECT p.id, p.business_id, p.state, p.note, p.created_at, p.updated_at,
		       b.id, COALESCE(b.place_id, ''), COALESCE(b.data_id, ''), COALESCE(b.cid, ''),
		       b.name, b.category, b.area, b.address, b.phone, b.website, b.website_host,
		       b.created_at, b.updated_at
		FROM prospects p
		JOIN businesses b ON b.id = p.business_id
		WHERE b.website != ''
		  AND (p.state = 'new' OR (p.state = 'enrich_failed' AND p.updated_at <= ?))
		ORDER BY p.id ASC
		LIMIT ?`, cutoffRFC3339, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []ProspectWithBusiness
	for rows.Next() {
		var pw ProspectWithBusiness
		if err := rows.Scan(
			&pw.Prospect.ID, &pw.Prospect.BusinessID, &pw.Prospect.State, &pw.Prospect.Note,
			&pw.Prospect.CreatedAt, &pw.Prospect.UpdatedAt,
			&pw.Business.ID, &pw.Business.PlaceID, &pw.Business.DataID, &pw.Business.CID,
			&pw.Business.Name, &pw.Business.Category, &pw.Business.Area, &pw.Business.Address,
			&pw.Business.Phone, &pw.Business.Website, &pw.Business.WebsiteHost,
			&pw.Business.CreatedAt, &pw.Business.UpdatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, pw)
	}
	return out, rows.Err()
}

// ListVerifiedProspectsWithEvidence returns prospects in state 'verified' that
// have an evidence row, oldest first, up to limit.
func (s *Store) ListVerifiedProspectsWithEvidence(limit int) ([]ProspectWithBusiness, error) {
	rows, err := s.db.Query(`
		SELECT p.id, p.business_id, p.state, p.note, p.created_at, p.updated_at,
		       b.id, COALESCE(b.place_id, ''), COALESCE(b.data_id, ''), COALESCE(b.cid, ''),
		       b.name, b.category, b.area, b.address, b.phone, b.website, b.website_host,
		       b.created_at, b.updated_at
		FROM prospects p
		JOIN businesses b ON b.id = p.business_id
		JOIN evidence e ON e.prospect_id = p.id
		WHERE p.state = 'verified'
		ORDER BY p.id ASC
		LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []ProspectWithBusiness
	for rows.Next() {
		var pw ProspectWithBusiness
		if err := rows.Scan(
			&pw.Prospect.ID, &pw.Prospect.BusinessID, &pw.Prospect.State, &pw.Prospect.Note,
			&pw.Prospect.CreatedAt, &pw.Prospect.UpdatedAt,
			&pw.Business.ID, &pw.Business.PlaceID, &pw.Business.DataID, &pw.Business.CID,
			&pw.Business.Name, &pw.Business.Category, &pw.Business.Area, &pw.Business.Address,
			&pw.Business.Phone, &pw.Business.Website, &pw.Business.WebsiteHost,
			&pw.Business.CreatedAt, &pw.Business.UpdatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, pw)
	}
	return out, rows.Err()
}

// UpdateProspectState updates a prospect's state and note.
func (s *Store) UpdateProspectState(prospectID int64, state, note string) error {
	_, err := s.db.Exec(
		`UPDATE prospects SET state = ?, note = ?, updated_at = ? WHERE id = ?`,
		state, note, s.Now(), prospectID,
	)
	return err
}

// CountProspectsByState returns a map of prospect state to count.
func (s *Store) CountProspectsByState() (map[string]int, error) {
	rows, err := s.db.Query(`SELECT state, COUNT(*) FROM prospects GROUP BY state`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	counts := map[string]int{}
	for rows.Next() {
		var st string
		var n int
		if err := rows.Scan(&st, &n); err != nil {
			return nil, err
		}
		counts[st] = n
	}
	return counts, rows.Err()
}

// ListProspectsWithoutEvidence returns prospects that have no evidence row yet,
// oldest first, so `capture` can offer a numbered list instead of making the
// operator look up an ID.
func (s *Store) ListProspectsWithoutEvidence(limit int) ([]ProspectWithBusiness, error) {
	rows, err := s.db.Query(`
		SELECT p.id, p.business_id, p.state, p.note, p.created_at, p.updated_at,
		       b.id, COALESCE(b.place_id, ''), COALESCE(b.data_id, ''), COALESCE(b.cid, ''),
		       b.name, b.category, b.area, b.address, b.phone, b.website, b.website_host,
		       b.created_at, b.updated_at
		FROM prospects p
		JOIN businesses b ON b.id = p.business_id
		LEFT JOIN evidence e ON e.prospect_id = p.id
		WHERE e.id IS NULL
		ORDER BY p.id ASC
		LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []ProspectWithBusiness
	for rows.Next() {
		var pw ProspectWithBusiness
		if err := rows.Scan(
			&pw.Prospect.ID, &pw.Prospect.BusinessID, &pw.Prospect.State, &pw.Prospect.Note,
			&pw.Prospect.CreatedAt, &pw.Prospect.UpdatedAt,
			&pw.Business.ID, &pw.Business.PlaceID, &pw.Business.DataID, &pw.Business.CID,
			&pw.Business.Name, &pw.Business.Category, &pw.Business.Area, &pw.Business.Address,
			&pw.Business.Phone, &pw.Business.Website, &pw.Business.WebsiteHost,
			&pw.Business.CreatedAt, &pw.Business.UpdatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, pw)
	}
	return out, rows.Err()
}

// ListAllProspects returns all prospects joined with their business, oldest first, up to limit.
func (s *Store) ListAllProspects(limit int) ([]ProspectWithBusiness, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.db.Query(`
		SELECT p.id, p.business_id, p.state, p.note, p.created_at, p.updated_at,
		       b.id, COALESCE(b.place_id, ''), COALESCE(b.data_id, ''), COALESCE(b.cid, ''),
		       b.name, b.category, b.area, b.address, b.phone, b.website, b.website_host,
		       b.rating, b.review_count, b.created_at, b.updated_at
		FROM prospects p
		JOIN businesses b ON b.id = p.business_id
		ORDER BY p.id ASC
		LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []ProspectWithBusiness
	for rows.Next() {
		var pw ProspectWithBusiness
		var rating sql.NullFloat64
		var revCount sql.NullInt64
		if err := rows.Scan(
			&pw.Prospect.ID, &pw.Prospect.BusinessID, &pw.Prospect.State, &pw.Prospect.Note,
			&pw.Prospect.CreatedAt, &pw.Prospect.UpdatedAt,
			&pw.Business.ID, &pw.Business.PlaceID, &pw.Business.DataID, &pw.Business.CID,
			&pw.Business.Name, &pw.Business.Category, &pw.Business.Area, &pw.Business.Address,
			&pw.Business.Phone, &pw.Business.Website, &pw.Business.WebsiteHost,
			&rating, &revCount, &pw.Business.CreatedAt, &pw.Business.UpdatedAt,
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
		out = append(out, pw)
	}
	return out, rows.Err()
}

