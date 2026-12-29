package store

import (
	"context"
	"database/sql"
	"strings"
)

// Reply represents a row in the replies table.
type Reply struct {
	ID          int64
	ProspectID  int64
	SendID      *int64
	MessageID   string
	InReplyTo   string
	FromAddress string
	Subject     string
	ReceivedAt  string
	Snippet     string
	IsAuto      bool
	Kind        string
}

// InsertReplyAndStop inserts a reply (deduplicated on message_id), sets the
// prospect to 'replied' and its latest draft to 'stopped', and if kind is
// 'unsubscribe' adds the sender to suppressions. Returns inserted=true if new.
func (s *Store) InsertReplyAndStop(r Reply) (bool, error) {
	var inserted bool
	now := s.Now()
	isAuto := 0
	if r.IsAuto {
		isAuto = 1
	}
	kind := r.Kind
	if kind == "" {
		kind = "reply"
	}
	fromAddr := strings.ToLower(strings.TrimSpace(r.FromAddress))

	err := s.Tx(context.Background(), func(tx *sql.Tx) error {
		res, err := tx.Exec(`
			INSERT OR IGNORE INTO replies (
				prospect_id, send_id, message_id, in_reply_to, from_address,
				subject, received_at, snippet, is_auto, kind
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			r.ProspectID, r.SendID, r.MessageID, r.InReplyTo, fromAddr,
			r.Subject, r.ReceivedAt, r.Snippet, isAuto, kind,
		)
		if err != nil {
			return err
		}
		aff, _ := res.RowsAffected()
		if aff == 0 {
			return nil
		}
		inserted = true

		if _, err := tx.Exec(
			`UPDATE prospects SET state = 'replied', updated_at = ? WHERE id = ?`,
			now, r.ProspectID,
		); err != nil {
			return err
		}
		if _, err := tx.Exec(`
			UPDATE drafts SET state = 'stopped'
			WHERE id = (SELECT id FROM drafts WHERE prospect_id = ? ORDER BY revision DESC, id DESC LIMIT 1)`,
			r.ProspectID,
		); err != nil {
			return err
		}
		if kind == "unsubscribe" && fromAddr != "" {
			if _, err := tx.Exec(`
				INSERT OR IGNORE INTO suppressions (email, reason, note, created_at)
				VALUES (?, 'unsubscribe', ?, ?)`,
				fromAddr, r.Subject, now,
			); err != nil {
				return err
			}
		}
		return nil
	})
	return inserted, err
}
