package store

import "database/sql"

// Clip represents a row in the clips table.
type Clip struct {
	ID            int64
	ProspectID    int64
	EvidenceID    int64
	MP4Path       string
	GIFPath       string
	PosterPath    string
	MP4URL        string
	GIFURL        string
	PosterURL     string
	GIFBytes      int64
	State         string
	DurationMS    int
	Width         int
	Height        int
	FFmpegVersion string
	Error         string
	RenderedAt    string
	CreatedAt     string
}

// InsertClip records a clip render attempt (rendered, failed, or refused).
func (s *Store) InsertClip(c Clip) (int64, error) {
	now := s.Now()
	if c.CreatedAt == "" {
		c.CreatedAt = now
	}
	if c.State == "" {
		c.State = "pending"
	}
	if c.DurationMS == 0 {
		c.DurationMS = 25000
	}
	if c.Width == 0 {
		c.Width = 1080
	}
	if c.Height == 0 {
		c.Height = 1920
	}
	res, err := s.db.Exec(`
		INSERT INTO clips (
			prospect_id, evidence_id, mp4_path, gif_path, poster_path,
			mp4_url, gif_url, poster_url, gif_bytes, state,
			duration_ms, width, height, ffmpeg_version, error, rendered_at, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ProspectID, c.EvidenceID, c.MP4Path, c.GIFPath, c.PosterPath,
		c.MP4URL, c.GIFURL, c.PosterURL, c.GIFBytes, c.State,
		c.DurationMS, c.Width, c.Height, c.FFmpegVersion, c.Error, nullString(c.RenderedAt), c.CreatedAt,
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// GetLatestClip returns the newest clip row for prospectID, or nil if none exists.
func (s *Store) GetLatestClip(prospectID int64) (*Clip, error) {
	var c Clip
	var renderedAt sql.NullString
	err := s.db.QueryRow(`
		SELECT id, prospect_id, evidence_id, mp4_path, gif_path, poster_path,
		       mp4_url, gif_url, poster_url, gif_bytes, state,
		       duration_ms, width, height, ffmpeg_version, error, rendered_at, created_at
		FROM clips
		WHERE prospect_id = ?
		ORDER BY id DESC
		LIMIT 1`, prospectID,
	).Scan(
		&c.ID, &c.ProspectID, &c.EvidenceID, &c.MP4Path, &c.GIFPath, &c.PosterPath,
		&c.MP4URL, &c.GIFURL, &c.PosterURL, &c.GIFBytes, &c.State,
		&c.DurationMS, &c.Width, &c.Height, &c.FFmpegVersion, &c.Error, &renderedAt, &c.CreatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	c.RenderedAt = renderedAt.String
	return &c, nil
}

// CountClipsByState returns a map of clip state to count.
func (s *Store) CountClipsByState() (map[string]int, error) {
	rows, err := s.db.Query(`SELECT state, COUNT(*) FROM clips GROUP BY state`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var st string
		var n int
		if err := rows.Scan(&st, &n); err != nil {
			return nil, err
		}
		out[st] = n
	}
	return out, rows.Err()
}
