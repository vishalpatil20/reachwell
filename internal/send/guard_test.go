package send

import (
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
	sentToday  int
	domainSent map[string]int
	lastSend   time.Time
	attempts   []store.SendAttempt
}

func (f *fakeGuardStore) IsSuppressed(email string) (bool, error) {
	return f.suppressed[strings.ToLower(email)], nil
}

func (f *fakeGuardStore) CountSendsOnDate(_ string) (int, error) {
	return f.sentToday, nil
}

func (f *fakeGuardStore) CountSendsToDomainOnDate(domain, _ string) (int, error) {
	return f.domainSent[strings.ToLower(domain)], nil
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
	// Tuesday 2026-12-29 11:00 IST (inside 09:30-18:30 weekday window)
	now := time.Date(2026, 12, 29, 11, 0, 0, 0, loc)
	fs := &fakeGuardStore{
		suppressed: map[string]bool{},
		domainSent: map[string]int{},
		lastSend:   now.Add(-5 * time.Minute),
	}
	cfg := config.Defaults()
	cfg.FromAddress = "outreach@outreach.example.com"
	cfg.FromName = "Vishal Patil"
	cfg.UnsubscribeAddress = "unsubscribe@outreach.example.com"
	cfg.ProtectedDomains = []string{"example.com"}

	in := GuardInput{
		Config:    &cfg,
		Store:     fs,
		Now:       now,
		Prospect:  store.Prospect{ID: 1, State: "approved"},
		Business:  store.Business{Name: "Fake Dental"},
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
			name: "5 confirmation refused",
			mutate: func(in *GuardInput, fs *fakeGuardStore) {
				in.ConfirmIn = strings.NewReader("yes\n")
			},
			wantOutcome: "refused_confirmation",
			wantErrSub:  "confirmation not given, nothing sent",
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
				// 2026-12-27 is Sunday
				in.Now = time.Date(2026, 12, 27, 11, 0, 0, 0, loc)
			},
			wantOutcome: "blocked_window",
			wantErrSub:  "weekend",
		},
		{
			name: "7 protected domain refused",
			mutate: func(in *GuardInput, fs *fakeGuardStore) {
				in.Config.FromAddress = "vishal@example.com"
			},
			wantOutcome: "blocked_primary_domain",
			wantErrSub:  "protected domain example.com",
		},
		{
			name: "7 protected domain allowed with flag",
			mutate: func(in *GuardInput, fs *fakeGuardStore) {
				in.Config.FromAddress = "vishal@example.com"
				in.AllowPrimaryDomain = true
			},
			wantProceed: true,
		},
		{
			name: "8 daily cap stops at 20",
			mutate: func(in *GuardInput, fs *fakeGuardStore) {
				fs.sentToday = 20
			},
			wantOutcome: "blocked_cap",
			wantErrSub:  "daily cap reached",
		},
		{
			name: "8 daily cap hard ceiling clamps at 50",
			mutate: func(in *GuardInput, fs *fakeGuardStore) {
				in.Config.DailyCap = 100
				fs.sentToday = 50
			},
			wantOutcome: "blocked_cap",
			wantErrSub:  "50 of 50",
		},
		{
			name: "9 per-domain cap refuses second message in one day",
			mutate: func(in *GuardInput, fs *fakeGuardStore) {
				fs.domainSent["fake-dental.example.com"] = 1
			},
			wantOutcome: "blocked_domain_cap",
			wantErrSub:  "per-domain cap reached",
		},
		{
			name: "10 minimum gap enforced",
			mutate: func(in *GuardInput, fs *fakeGuardStore) {
				fs.lastSend = in.Now.Add(-15 * time.Second)
			},
			wantOutcome: "blocked_gap",
			wantErrSub:  "minimum gap",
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

func TestFreeMailPerDomainCap(t *testing.T) {
	// Business A already received a send today (recorded under its website_host).
	// Business B also uses gmail.com, with a different website_host: must be allowed.
	in, fs := baseGuardInput(t)
	in.Business.WebsiteHost = "clinic-b.example.com"
	in.Contact.Email = "clinicb.owner@gmail.com"
	fs.domainSent["clinic-a.example.com"] = 1
	fs.domainSent["gmail.com"] = 1 // even if gmail.com had a legacy count, clinic-b is keyed by its website_host

	out := CheckGuards(in)
	if !out.Proceed {
		t.Fatalf("expected different business on gmail.com to proceed, got outcome=%q err=%v", out.Outcome, out.Err)
	}

	// Second send to Business A (same website_host) on gmail.com: must be refused.
	in2, fs2 := baseGuardInput(t)
	in2.Business.WebsiteHost = "clinic-a.example.com"
	in2.Contact.Email = "staff.a@gmail.com"
	fs2.domainSent["clinic-a.example.com"] = 1

	out2 := CheckGuards(in2)
	if out2.Proceed || out2.Outcome != "blocked_domain_cap" {
		t.Fatalf("expected same business on gmail.com to hit blocked_domain_cap, got proceed=%v outcome=%q err=%v", out2.Proceed, out2.Outcome, out2.Err)
	}

	// Free-mail recipient with empty website_host skips the per-domain cap.
	in3, fs3 := baseGuardInput(t)
	in3.Business.WebsiteHost = ""
	in3.Contact.Email = "clinic.c@gmail.com"
	fs3.domainSent["gmail.com"] = 5

	out3 := CheckGuards(in3)
	if !out3.Proceed {
		t.Fatalf("expected free-mail with empty website_host to skip per-domain cap, got outcome=%q err=%v", out3.Outcome, out3.Err)
	}
}

func TestCheapChecksRunBeforeConfirmation(t *testing.T) {
	in, fs := baseGuardInput(t)
	fs.sentToday = 20 // daily cap reached
	prompted := false
	in.ConfirmPrompt = func() {
		prompted = true
	}

	out := CheckGuards(in)
	if out.Proceed || out.Outcome != "blocked_cap" {
		t.Fatalf("expected blocked_cap, got proceed=%v outcome=%q err=%v", out.Proceed, out.Outcome, out.Err)
	}
	if prompted {
		t.Fatal("ConfirmPrompt must not be called when a cheap guard (daily cap) already failed")
	}
}

func TestAppendUnsubscribeLineOnce(t *testing.T) {
	body := "Hi,\n\nFake body."
	once := AppendUnsubscribeLine(body, "unsubscribe@example.com")
	if !strings.Contains(once, UnsubscribeLine) {
		t.Fatalf("expected unsubscribe line to be appended: %q", once)
	}
	twice := AppendUnsubscribeLine(once, "unsubscribe@example.com")
	if strings.Count(twice, UnsubscribeLine) != 1 {
		t.Fatalf("expected unsubscribe line exactly once, got: %q", twice)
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
				path := strings.Trim(imp.Path.Value, `"`)
				if strings.HasSuffix(path, "/internal/send") {
					t.Fatalf("%s must not import %s", fileName, path)
				}
			}
		}
	}
}
