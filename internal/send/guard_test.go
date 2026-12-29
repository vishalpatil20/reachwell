package send

import (
	"bytes"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vishalpatil20/reachwell/internal/config"
	"github.com/vishalpatil20/reachwell/internal/store"
)

type fakeGuardStore struct {
	suppressed map[string]bool
	sentToday  map[string]int
	hostSent   map[string]int // key: profile + "|" + siteHost
	lastSend   time.Time
	attempts   []store.SendAttempt
}

func (f *fakeGuardStore) IsSuppressed(email string) (bool, error) {
	return f.suppressed[strings.ToLower(email)], nil
}

func (f *fakeGuardStore) CountSendsOnDateForProfile(profile, _ string) (int, error) {
	return f.sentToday[profile], nil
}

func (f *fakeGuardStore) CountSendsToSiteHostOnDateForProfile(profile, siteHost, _ string) (int, error) {
	return f.hostSent[profile+"|"+strings.ToLower(siteHost)], nil
}

func (f *fakeGuardStore) LastSendTime() (time.Time, error) {
	return f.lastSend, nil
}

func (f *fakeGuardStore) InsertSendAttempt(a store.SendAttempt) error {
	f.attempts = append(f.attempts, a)
	return nil
}

func baseGuardInput(t *testing.T) (GuardInput, *fakeGuardStore) {
	t.Helper()
	loc, err := time.LoadLocation("Asia/Kolkata")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 29, 11, 0, 0, 0, loc) // Tuesday 11:00 IST
	fs := &fakeGuardStore{
		suppressed: map[string]bool{},
		sentToday:  map[string]int{},
		hostSent:   map[string]int{},
		lastSend:   now.Add(-5 * time.Minute),
	}
	cfg := config.Defaults()
	cfg.UnsubscribeAddress = "unsubscribe@outreach.example.com"
	cfg.ProtectedDomains = []string{"agency.example.com"}

	prof := config.Profile{
		Name:         "dedicated",
		FromAddress:  "vishal@outreach.example.com",
		FromName:     "Vishal Patil",
		ReplyTo:      "vishal@agency.example.com",
		DailyCap:     20,
		PerDomainCap: 1,
	}

	in := GuardInput{
		Config:    &cfg,
		Profile:   prof,
		Store:     fs,
		Now:       now,
		Prospect:  store.Prospect{ID: 1, State: "approved"},
		Business:  store.Business{Name: "Fake Dental", WebsiteHost: "fake-dental.example.com"},
		Contact:   &store.Contact{ID: 10, ProspectID: 1, Email: "info@fake-dental.example.com", Verification: "valid"},
		Draft:     &store.Draft{ID: 20, ProspectID: 1, ContactID: 10, State: "approved", Subject: "Fake", Body: "Fake body"},
		Live:      true,
		ConfirmIn: strings.NewReader("SEND FOR REAL\n"),
	}
	return in, fs
}

func TestGuardsInOrder(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Kolkata")

	cases := []struct {
		name        string
		mutate      func(in *GuardInput, fs *fakeGuardStore)
		wantProceed bool
		wantDryRun  bool
		wantOutcome string
		wantErrSub  string
	}{
		{
			name:        "all guards pass",
			mutate:      func(in *GuardInput, fs *fakeGuardStore) {},
			wantProceed: true,
		},
		{
			name: "1 not approved",
			mutate: func(in *GuardInput, fs *fakeGuardStore) {
				in.Draft.State = "pending"
			},
			wantOutcome: "blocked_not_approved",
			wantErrSub:  "refused:",
		},
		{
			name: "2 contact not valid",
			mutate: func(in *GuardInput, fs *fakeGuardStore) {
				in.Contact.Verification = "risky"
			},
			wantOutcome: "blocked_contact_state",
			wantErrSub:  "refused:",
		},
		{
			name: "3 suppressed",
			mutate: func(in *GuardInput, fs *fakeGuardStore) {
				fs.suppressed["info@fake-dental.example.com"] = true
			},
			wantOutcome: "blocked_suppression",
			wantErrSub:  "suppression list",
		},
		{
			name: "4 dry run when --live absent",
			mutate: func(in *GuardInput, fs *fakeGuardStore) {
				in.Live = false
			},
			wantDryRun:  true,
			wantOutcome: "dry_run",
		},
		{
			name: "5 protected domain refused",
			mutate: func(in *GuardInput, fs *fakeGuardStore) {
				in.Profile.Name = "agency"
				in.Profile.FromAddress = "vishal@agency.example.com"
			},
			wantOutcome: "blocked_primary_domain",
			wantErrSub:  "profile agency sends from agency.example.com, which is a protected domain",
		},
		{
			name: "5 protected domain allowed with flag",
			mutate: func(in *GuardInput, fs *fakeGuardStore) {
				in.Profile.Name = "agency"
				in.Profile.FromAddress = "vishal@agency.example.com"
				in.AllowPrimaryDomain = true
			},
			wantProceed: true,
		},
		{
			name: "6 outside send window (hour)",
			mutate: func(in *GuardInput, fs *fakeGuardStore) {
				in.Now = time.Date(2026, 12, 29, 22, 0, 0, 0, loc)
			},
			wantOutcome: "blocked_window",
			wantErrSub:  "outside send window",
		},
		{
			name: "6 outside send window (weekend)",
			mutate: func(in *GuardInput, fs *fakeGuardStore) {
				in.Now = time.Date(2026, 12, 27, 11, 0, 0, 0, loc) // Sunday
			},
			wantOutcome: "blocked_window",
			wantErrSub:  "weekend",
		},
		{
			name: "7 daily cap per profile stops at 20",
			mutate: func(in *GuardInput, fs *fakeGuardStore) {
				fs.sentToday["dedicated"] = 20
			},
			wantOutcome: "blocked_cap",
			wantErrSub:  "daily cap reached",
		},
		{
			name: "7 daily cap isolated per profile",
			mutate: func(in *GuardInput, fs *fakeGuardStore) {
				fs.sentToday["agency"] = 20
				fs.sentToday["dedicated"] = 0
			},
			wantProceed: true,
		},
		{
			name: "7 daily cap hard ceiling clamps at 50",
			mutate: func(in *GuardInput, fs *fakeGuardStore) {
				in.Profile.DailyCap = 100
				fs.sentToday["dedicated"] = 50
			},
			wantOutcome: "blocked_cap",
			wantErrSub:  "50 of 50",
		},
		{
			name: "8 per-business-domain cap refuses second message to same site_host",
			mutate: func(in *GuardInput, fs *fakeGuardStore) {
				fs.hostSent["dedicated|fake-dental.example.com"] = 1
			},
			wantOutcome: "blocked_domain_cap",
			wantErrSub:  "per-domain cap reached",
		},
		{
			name: "8 freemail skips per-domain cap completely",
			mutate: func(in *GuardInput, fs *fakeGuardStore) {
				in.Contact.Email = "owner@gmail.com"
				fs.hostSent["dedicated|fake-dental.example.com"] = 1
			},
			wantProceed: true,
		},
		{
			name: "9 minimum gap enforced",
			mutate: func(in *GuardInput, fs *fakeGuardStore) {
				fs.lastSend = in.Now.Add(-15 * time.Second)
			},
			wantOutcome: "blocked_gap",
			wantErrSub:  "minimum gap",
		},
		{
			name: "10 confirmation refused",
			mutate: func(in *GuardInput, fs *fakeGuardStore) {
				in.ConfirmIn = strings.NewReader("yes\n")
			},
			wantOutcome: "refused_confirmation",
			wantErrSub:  "confirmation not given, nothing sent",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in, fs := baseGuardInput(t)
			tc.mutate(&in, fs)
			out := CheckGuards(in)
			if out.Proceed != tc.wantProceed {
				t.Fatalf("Proceed = %v, want %v (err=%v)", out.Proceed, tc.wantProceed, out.Err)
			}
			if out.DryRun != tc.wantDryRun {
				t.Fatalf("DryRun = %v, want %v", out.DryRun, tc.wantDryRun)
			}
			if tc.wantOutcome != "" {
				if out.Outcome != tc.wantOutcome {
					t.Fatalf("Outcome = %q, want %q", out.Outcome, tc.wantOutcome)
				}
				if len(fs.attempts) != 1 || fs.attempts[0].Outcome != tc.wantOutcome {
					t.Fatalf("expected 1 send_attempt with outcome %q, got %+v", tc.wantOutcome, fs.attempts)
				}
			}
			if tc.wantErrSub != "" {
				if out.Err == nil || !strings.Contains(out.Err.Error(), tc.wantErrSub) {
					t.Fatalf("expected error containing %q, got %v", tc.wantErrSub, out.Err)
				}
			}
		})
	}
}

func TestCheapChecksRunBeforeConfirmation(t *testing.T) {
	in, fs := baseGuardInput(t)
	fs.sentToday["dedicated"] = 20
	prompted := false
	in.ConfirmPrompt = func() { prompted = true }

	out := CheckGuards(in)
	if out.Proceed || out.Outcome != "blocked_cap" {
		t.Fatalf("expected blocked_cap, got %+v", out)
	}
	if prompted {
		t.Fatal("ConfirmPrompt must not be called when a cheap guard already refused")
	}
}

func TestMultipartMessageWithAndWithoutClip(t *testing.T) {
	in, _ := baseGuardInput(t)
	clip := &store.Clip{
		State:  "rendered",
		MP4URL: "https://clips.example.com/1-2026-12-29.mp4",
		GIFURL: "https://clips.example.com/1-2026-12-29.gif",
	}
	pm, err := PrepareMessage(in.Config, in.Profile, "Fake Dental", "info@fake-dental.example.com", "fake-dental.example.com", "Fake Subject", "Hi,\n\nFake body.\n\n"+UnsubscribeLine, clip)
	if err != nil {
		t.Fatalf("PrepareMessage with clip failed: %v", err)
	}
	var raw bytes.Buffer
	if _, err := pm.Msg.WriteTo(&raw); err != nil {
		t.Fatal(err)
	}
	mime := raw.String()
	if !strings.Contains(mime, "multipart/alternative") {
		t.Fatalf("expected multipart/alternative:\n%s", mime)
	}
	plainIdx := strings.Index(mime, "text/plain")
	htmlIdx := strings.Index(mime, "text/html")
	if plainIdx < 0 || htmlIdx < 0 || plainIdx > htmlIdx {
		t.Fatalf("expected text/plain before text/html (plain=%d html=%d)", plainIdx, htmlIdx)
	}
	if !strings.Contains(pm.HTMLBody, clip.GIFURL) || !strings.Contains(pm.HTMLBody, clip.MP4URL) {
		t.Fatalf("HTML body missing clip URLs: %s", pm.HTMLBody)
	}
	if strings.Contains(strings.ToLower(mime), "base64") {
		t.Fatal("message must not contain base64 image bytes")
	}
	if !strings.Contains(mime, "List-Unsubscribe-Post: List-Unsubscribe=One-Click") {
		t.Fatal("missing List-Unsubscribe-Post header")
	}

	// Without clip: no HTML block at all.
	pmNoClip, err := PrepareMessage(in.Config, in.Profile, "Fake Dental", "info@fake-dental.example.com", "fake-dental.example.com", "Fake Subject", "Hi,\n\nFake body.\n\n"+UnsubscribeLine, nil)
	if err != nil {
		t.Fatalf("PrepareMessage without clip failed: %v", err)
	}
	if pmNoClip.HTMLBody != "" {
		t.Fatalf("expected no HTML block when no clip exists, got: %q", pmNoClip.HTMLBody)
	}
}

func TestAppendUnsubscribeLineOnce(t *testing.T) {
	body := "Hi,\n\nFake body."
	once := AppendUnsubscribeLine(body, "unsubscribe@example.com")
	if !strings.Contains(once, UnsubscribeLine) {
		t.Fatalf("expected unsubscribe line appended: %q", once)
	}
	twice := AppendUnsubscribeLine(once, "unsubscribe@example.com")
	if strings.Count(twice, UnsubscribeLine) != 1 {
		t.Fatalf("expected unsubscribe line exactly once: %q", twice)
	}
}

func TestReviewDoesNotImportSend(t *testing.T) {
	fset := token.NewFileSet()
	reviewDir := filepath.Join("..", "review")
	pkgs, err := parser.ParseDir(fset, reviewDir, nil, parser.ImportsOnly)
	if err != nil {
		t.Fatalf("parse internal/review: %v", err)
	}
	for _, pkg := range pkgs {
		for fileName, f := range pkg.Files {
			for _, imp := range f.Imports {
				p := strings.Trim(imp.Path.Value, `"`)
				if strings.HasSuffix(p, "/internal/send") {
					t.Fatalf("%s must not import %s", fileName, p)
				}
			}
		}
	}
}
