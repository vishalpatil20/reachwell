package store

import (
	"context"
	"database/sql"
	"strings"
	"time"
)

// Send represents a row in the sends table.
type Send struct {
	ID              int64
	ProspectID      int64
	ContactID       int64
	DraftID         int64
	MessageID       string
	FromAddress     string
	ToAddress       string
	RecipientDomain string
	SentOn          string
	SentAt          string
	SMTPResponse    string
}

// SendAttempt represents a row in the send_attempts table.
type SendAttempt struct {
	ID         int64
	ProspectID int64
	ContactID  *int64
	At         string
	Mode       string
	Outcome    string
	Detail     string
}

// InsertSendAttempt records any send attempt (live, dry_run, refusal, or error).
func (s *Store) InsertSendAttempt(a SendAttempt) error {
	at := a.At
	if at == "" {
		at = s.Now()
	}
	_, err := s.db.Exec(`
		INSERT INTO send_attempts (prospect_id, contact_id, at, mode, outcome, detail)
		VALUES (?, ?, ?, ?, ?, ?)`,
		a.ProspectID, a.ContactID, at, a.Mode, a.Outcome, a.Detail,
	)
	return err
}

// RecordLiveSend inserts the sends row, marks prospect and draft as 'sent',
// and records the 'sent' send_attempts row atomically.
func (s *Store) RecordLiveSend(snd Send) (int64, error) {
	var id int64
	err := s.Tx(context.Background(), func(tx *sql.Tx) error {
		res, err := tx.Exec(`
			INSERT INTO sends (
				prospect_id, contact_id, draft_id, message_id, from_address,
				to_address, recipient_domain, sent_on, sent_at, smtp_response
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			snd.ProspectID, snd.ContactID, snd.DraftID, snd.MessageID, snd.FromAddress,
			snd.ToAddress, strings.ToLower(snd.RecipientDomain), snd.SentOn, snd.SentAt, snd.SMTPResponse,
		)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(
			`UPDATE prospects SET state = 'sent', updated_at = ? WHERE id = ?`,
			snd.SentAt, snd.ProspectID,
		); err != nil {
			return err
		}
		if _, err := tx.Exec(
			`UPDATE drafts SET state = 'sent' WHERE id = ?`,
			snd.DraftID,
		); err != nil {
			return err
		}
		_, err = tx.Exec(`
			INSERT INTO send_attempts (prospect_id, contact_id, at, mode, outcome, detail)
			VALUES (?, ?, ?, 'live', 'sent', ?)`,
			snd.ProspectID, snd.ContactID, snd.SentAt, snd.MessageID,
		)
		return err
	})
	return id, err
}

// CountSendsOnDate returns the number of live sends on sentOn (YYYY-MM-DD).
func (s *Store) CountSendsOnDate(sentOn string) (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM sends WHERE sent_on = ?`, sentOn).Scan(&n)
	return n, err
}

// CountSendsToDomainOnDate returns the number of live sends to domain on sentOn.
func (s *Store) CountSendsToDomainOnDate(domain, sentOn string) (int, error) {
	var n int
	err := s.db.QueryRow(
		`SELECT COUNT(*) FROM sends WHERE recipient_domain = ? AND sent_on = ?`,
		strings.ToLower(domain), sentOn,
	).Scan(&n)
	return n, err
}

// LastSendTime returns the timestamp of the most recent live send, or zero time if none.
func (s *Store) LastSendTime() (time.Time, error) {
	var sentAt sql.NullString
	err := s.db.QueryRow(`SELECT sent_at FROM sends ORDER BY id DESC LIMIT 1`).Scan(&sentAt)
	if err == sql.ErrNoRows || !sentAt.Valid || sentAt.String == "" {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	return time.Parse(time.RFC3339, sentAt.String)
}

// FindSendByMessageID looks up a send by its Message-ID header value.
func (s *Store) FindSendByMessageID(msgID string) (*Send, error) {
	msgID = strings.TrimSpace(msgID)
	if msgID == "" {
		return nil, nil
	}
	var snd Send
	err := s.db.QueryRow(`
		SELECT id, prospect_id, contact_id, draft_id, message_id, from_address,
		       to_address, recipient_domain, sent_on, sent_at, smtp_response
		FROM sends
		WHERE message_id = ?`, msgID,
	).Scan(
		&snd.ID, &snd.ProspectID, &snd.ContactID, &snd.DraftID, &snd.MessageID,
		&snd.FromAddress, &snd.ToAddress, &snd.RecipientDomain, &snd.SentOn,
		&snd.SentAt, &snd.SMTPResponse,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &snd, nil
}

// GetNextApprovedProspect returns the oldest prospect in state 'approved', or 0 if none.
func (s *Store) GetNextApprovedProspect() (int64, error) {
	var id int64
	err := s.db.QueryRow(`SELECT id FROM prospects WHERE state = 'approved' ORDER BY id ASC LIMIT 1`).Scan(&id)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	return id, err
}
