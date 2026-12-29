package track

import (
	"net/mail"
	"path/filepath"
	"testing"
	"time"

	"github.com/vishalpatil20/reachwell/internal/store"
)

func TestClassifyFixturesAndSequenceStop(t *testing.T) {
	cases := []struct {
		name       string
		msg        Message
		wantIsAuto bool
		wantKind   string
	}{
		{
			name: "normal reply",
			msg: Message{
				MessageID:   "<r1@fake-clinic.example.com>",
				FromAddress: "info@fake-clinic.example.com",
				Subject:     `Re: Fake Dental and "best dentist"`,
				Headers:     mail.Header{"Auto-Submitted": {"no"}},
				Body:        "Yes, please send over the two screenshots.",
			},
			wantIsAuto: false,
			wantKind:   "reply",
		},
		{
			name: "auto-reply header",
			msg: Message{
				MessageID:   "<r2@fake-clinic.example.com>",
				FromAddress: "info@fake-clinic.example.com",
				Subject:     "Re: Fake Dental",
				Headers:     mail.Header{"Auto-Submitted": {"auto-replied"}},
				Body:        "Thank you for your email. We will respond soon.",
			},
			wantIsAuto: true,
			wantKind:   "reply",
		},
		{
			name: "out of office subject",
			msg: Message{
				MessageID:   "<r3@fake-clinic.example.com>",
				FromAddress: "info@fake-clinic.example.com",
				Subject:     "Out of the Office: Re: Fake Dental",
				Headers:     mail.Header{},
				Body:        "I am away until Monday.",
			},
			wantIsAuto: true,
			wantKind:   "reply",
		},
		{
			name: "unsubscribe body",
			msg: Message{
				MessageID:   "<r4@fake-clinic.example.com>",
				FromAddress: "info@fake-clinic.example.com",
				Subject:     "Re: Fake Dental",
				Headers:     mail.Header{},
				Body:        "Please remove me from your list.",
			},
			wantIsAuto: false,
			wantKind:   "unsubscribe",
		},
	}

	loc, _ := time.LoadLocation("Asia/Kolkata")
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cls := Classify(tc.msg)
			if cls.IsAuto != tc.wantIsAuto {
				t.Fatalf("IsAuto = %v, want %v", cls.IsAuto, tc.wantIsAuto)
			}
			if cls.Kind != tc.wantKind {
				t.Fatalf("Kind = %q, want %q", cls.Kind, tc.wantKind)
			}

			// Verify end-to-end state transition in SQLite store:
			// prospect -> replied, draft -> stopped, and unsubscribe -> suppressed.
			s, err := store.Open(filepath.Join(t.TempDir(), "track.db"), loc)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()

			up, err := s.UpsertBusinessAndProspect(store.Business{
				PlaceID:     "fake-place-track",
				Name:        "Fake Dental",
				Website:     "https://fake-clinic.example.com",
				WebsiteHost: "fake-clinic.example.com",
			}, true)
			if err != nil {
				t.Fatal(err)
			}
			cid, _, err := s.InsertContact(store.Contact{
				ProspectID: up.ProspectID,
				Email:      "info@fake-clinic.example.com",
				Source:     "mailto",
				IsPrimary:  true,
			})
			if err != nil {
				t.Fatal(err)
			}
			d, err := s.SaveNewDraft(store.Draft{
				ProspectID: up.ProspectID,
				ContactID:  cid,
				Mode:       "template",
				Grounding:  "pass",
				Words:      10,
				Subject:    "Fake Subject",
				Body:       "Fake Body",
			})
			if err != nil {
				t.Fatal(err)
			}

			inserted, err := s.InsertReplyAndStop(store.Reply{
				ProspectID:  up.ProspectID,
				MessageID:   tc.msg.MessageID,
				FromAddress: tc.msg.FromAddress,
				Subject:     tc.msg.Subject,
				ReceivedAt:  s.Now(),
				Snippet:     Snippet(tc.msg.Body, 200),
				IsAuto:      cls.IsAuto,
				Kind:        cls.Kind,
			})
			if err != nil || !inserted {
				t.Fatalf("InsertReplyAndStop failed: inserted=%v err=%v", inserted, err)
			}

			pw, err := s.GetProspectWithBusiness(up.ProspectID)
			if err != nil || pw.Prospect.State != "replied" {
				t.Fatalf("expected prospect state 'replied', got %+v (err=%v)", pw, err)
			}
			latest, err := s.GetLatestDraft(up.ProspectID)
			if err != nil || latest.ID != d.ID || latest.State != "stopped" {
				t.Fatalf("expected draft state 'stopped', got %+v (err=%v)", latest, err)
			}
			if cls.Kind == "unsubscribe" {
				sup, err := s.IsSuppressed(tc.msg.FromAddress)
				if err != nil || !sup {
					t.Fatalf("expected sender to be suppressed on unsubscribe, got %v (err=%v)", sup, err)
				}
			}
		})
	}
}
