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
	Profile         string
	FromAddress     string
	ReplyTo         string
	ToAddress       string
	RecipientDomain string
	SiteHost        string
	CapCounted      bool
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
	capCounted := 0
	if snd.CapCounted {
		capCounted = 1
	}
	err := s.Tx(context.Background(), func(tx *sql.Tx) error {
		res, err := tx.Exec(`
			INSERT INTO sends (
				prospect_id, contact_id, draft_id, message_id, profile,
				from_address, reply_to, to_address, recipient_domain,
				site_host, cap_counted, sent_on, sent_at, smtp_response
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			snd.ProspectID, snd.ContactID, snd.DraftID, snd.MessageID, snd.Profile,
			snd.FromAddress, snd.ReplyTo, snd.ToAddress, strings.ToLower(snd.RecipientDomain),
			strings.ToLower(snd.SiteHost), capCounted, snd.SentOn, snd.SentAt, snd.SMTPResponse,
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

// CountSendsOnDateForProfile returns the number of live sends for profile on sentOn (YYYY-MM-DD).
func (s *Store) CountSendsOnDateForProfile(profile, sentOn string) (int, error) {
	var n int
	err := s.db.QueryRow(
		`SELECT COUNT(*) FROM sends WHERE profile = ? AND sent_on = ?`,
		profile, sentOn,
	).Scan(&n)
	return n, err
}

// CountSendsToSiteHostOnDateForProfile returns the number of cap-counted live sends
// from profile to siteHost on sentOn.
func (s *Store) CountSendsToSiteHostOnDateForProfile(profile, siteHost, sentOn string) (int, error) {
	var n int
	err := s.db.QueryRow(
		`SELECT COUNT(*) FROM sends WHERE profile = ? AND site_host = ? AND sent_on = ? AND cap_counted = 1`,
		profile, strings.ToLower(siteHost), sentOn,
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

// FindSendByMessageID looks up a send by its Message-ID header value (optionally scoped to profile).
func (s *Store) FindSendByMessageID(msgID, profile string) (*Send, error) {
	msgID = strings.TrimSpace(msgID)
	if msgID == "" {
		return nil, nil
	}
	var row *sql.Row
	if profile != "" {
		row = s.db.QueryRow(`
			SELECT id, prospect_id, contact_id, draft_id, message_id, profile,
			       from_address, reply_to, to_address, recipient_domain,
			       site_host, cap_counted, sent_on, sent_at, smtp_response
			FROM sends
			WHERE message_id = ? AND profile = ?`, msgID, profile)
	} else {
		row = s.db.QueryRow(`
			SELECT id, prospect_id, contact_id, draft_id, message_id, profile,
			       from_address, reply_to, to_address, recipient_domain,
			       site_host, cap_counted, sent_on, sent_at, smtp_response
			FROM sends
			WHERE message_id = ?`, msgID)
	}
	var snd Send
	var capCounted int
	err := row.Scan(
		&snd.ID, &snd.ProspectID, &snd.ContactID, &snd.DraftID, &snd.MessageID, &snd.Profile,
		&snd.FromAddress, &snd.ReplyTo, &snd.ToAddress, &snd.RecipientDomain,
		&snd.SiteHost, &capCounted, &snd.SentOn, &snd.SentAt, &snd.SMTPResponse,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	snd.CapCounted = capCounted == 1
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
