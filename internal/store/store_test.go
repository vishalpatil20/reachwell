package store

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMigrateAndAllTablesAndSuppressionTriggers(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.db")
	loc, err := time.LoadLocation("Asia/Kolkata")
	if err != nil {
		t.Fatal(err)
	}

	s, err := Open(dbPath, loc)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer s.Close()

	ver, err := s.SchemaVersion()
	if err != nil {
		t.Fatalf("SchemaVersion failed: %v", err)
	}
	if ver != 1 {
		t.Fatalf("expected schema version 1, got %d", ver)
	}

	// 1. runs
	runID, err := s.StartRun("find", "--category dental")
	if err != nil {
		t.Fatalf("StartRun failed: %v", err)
	}
	if err := s.FinishRun(runID, "businesses 1"); err != nil {
		t.Fatalf("FinishRun failed: %v", err)
	}

	// 2. businesses & 3. prospects (fake fixture)
	up, err := s.UpsertBusinessAndProspect(Business{
		PlaceID:     "fake-place-1",
		Name:        "Fake Dental Clinic",
		Category:    "dental clinic",
		Area:        "Indiranagar, Bengaluru",
		Website:     "https://fake-clinic.example.com",
		WebsiteHost: "fake-clinic.example.com",
		RunID:       &runID,
	}, true)
	if err != nil {
		t.Fatalf("UpsertBusinessAndProspect failed: %v", err)
	}
	if !up.BusinessCreated || !up.ProspectCreated {
		t.Fatalf("expected both business and prospect created, got %+v", up)
	}

	// 4. contacts
	contactID, inserted, err := s.InsertContact(Contact{
		ProspectID: up.ProspectID,
		Email:      "info@fake-clinic.example.com",
		Source:     "mailto",
		PageURL:    "https://fake-clinic.example.com/contact",
		IsPrimary:  true,
	})
	if err != nil || !inserted {
		t.Fatalf("InsertContact failed: inserted=%v err=%v", inserted, err)
	}
	if err := s.UpdateContactVerification(contactID, "valid", "250 OK", "mx.example.com"); err != nil {
		t.Fatalf("UpdateContactVerification failed: %v", err)
	}

	// 5. evidence
	if _, err := s.UpsertEvidence(Evidence{
		ProspectID: up.ProspectID,
		Query:      "best dentist in Indiranagar",
		Assistants: "chatgpt,perplexity",
		Seen:       false,
		Rivals:     "Fake Rival A, Fake Rival B",
		PageURL:    "https://fake-clinic.example.com/services",
		Why:        "the services page never names the area",
	}); err != nil {
		t.Fatalf("UpsertEvidence failed: %v", err)
	}

	// 6. drafts
	d, err := s.CreateDraft(up.ProspectID, contactID, "Fake Subject", "Fake Body")
	if err != nil {
		t.Fatalf("CreateDraft failed: %v", err)
	}
	if err := s.DecideDraft(d.ID, up.ProspectID, "approved"); err != nil {
		t.Fatalf("DecideDraft failed: %v", err)
	}

	// 7. sends & 8. send_attempts
	now := s.Now()
	sendID, err := s.RecordLiveSend(Send{
		ProspectID:      up.ProspectID,
		ContactID:       contactID,
		DraftID:         d.ID,
		MessageID:       "<deadbeef@example.com>",
		FromAddress:     "vishal@example.com",
		ToAddress:       "info@fake-clinic.example.com",
		RecipientDomain: "fake-clinic.example.com",
		SentOn:          "2026-12-29",
		SentAt:          now,
		SMTPResponse:    "250 OK",
	})
	if err != nil {
		t.Fatalf("RecordLiveSend failed: %v", err)
	}

	// 9. replies
	replied, err := s.InsertReplyAndStop(Reply{
		ProspectID:  up.ProspectID,
		SendID:      &sendID,
		MessageID:   "<reply1@fake-clinic.example.com>",
		InReplyTo:   "<deadbeef@example.com>",
		FromAddress: "info@fake-clinic.example.com",
		Subject:     "Re: Fake Subject",
		ReceivedAt:  now,
		Snippet:     "Thanks for reaching out",
		Kind:        "reply",
	})
	if err != nil || !replied {
		t.Fatalf("InsertReplyAndStop failed: replied=%v err=%v", replied, err)
	}

	// Foreign key enforcement check: inserting a prospect for a nonexistent business must fail.
	_, err = s.DB().Exec(`INSERT INTO prospects (business_id, state, created_at, updated_at) VALUES (99999, 'new', ?, ?)`, now, now)
	if err == nil {
		t.Fatal("expected foreign key constraint error for nonexistent business_id")
	}

	// 10. suppressions + triggers
	added, err := s.AddSuppression("optout@example.com", "manual", "fake fixture")
	if err != nil || !added {
		t.Fatalf("AddSuppression failed: added=%v err=%v", added, err)
	}
	sup, err := s.IsSuppressed("optout@example.com")
	if err != nil || !sup {
		t.Fatalf("expected optout@example.com to be suppressed, got %v (err=%v)", sup, err)
	}

	// Assert DELETE FROM suppressions aborts with the trigger's message.
	_, err = s.DB().Exec(`DELETE FROM suppressions WHERE email = 'optout@example.com'`)
	if err == nil || !strings.Contains(err.Error(), "the suppression list cannot be cleared") {
		t.Fatalf("expected delete trigger abort, got: %v", err)
	}

	// Assert UPDATE suppressions SET email aborts with the trigger's message.
	_, err = s.DB().Exec(`UPDATE suppressions SET email = 'other@example.com' WHERE email = 'optout@example.com'`)
	if err == nil || !strings.Contains(err.Error(), "a suppression row cannot be rewritten") {
		t.Fatalf("expected update trigger abort, got: %v", err)
	}
}
