package draft

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vishalpatil20/reachwell/internal/store"
)

func TestDefaultTemplateMatchesRepoFile(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "templates", "first-touch.txt"))
	if err != nil {
		t.Fatalf("read templates/first-touch.txt: %v", err)
	}
	got := strings.ReplaceAll(string(b), "\r\n", "\n")
	if got != DefaultTemplate {
		t.Fatalf("DefaultTemplate does not match templates/first-touch.txt")
	}
}

func TestAssembleGoldenAndRefusals(t *testing.T) {
	tmpl, err := LoadTemplate("")
	if err != nil {
		t.Fatalf("LoadTemplate failed: %v", err)
	}

	// Fake fixture using example.com.
	biz := store.Business{
		Name:        "Fake Dental Studio",
		Category:    "dentist",
		Area:        "Indiranagar, Bengaluru",
		Website:     "https://fake-dental.example.com",
		WebsiteHost: "fake-dental.example.com",
	}
	ev := &store.Evidence{
		ProspectID: 12,
		Query:      "best dentist in Indiranagar",
		Assistants: "chatgpt,perplexity",
		Seen:       false,
		Rivals:     "Fake Rival A, Fake Rival B",
		PageURL:    "https://fake-dental.example.com/services",
		Why:        "the services page never names Indiranagar or implants",
	}

	subj, body, err := Assemble(tmpl, biz, ev, "Vishal Patil", "unsubscribe@example.com")
	if err != nil {
		t.Fatalf("Assemble failed: %v", err)
	}

	wantSubj := `Fake Dental Studio and "best dentist in Indiranagar"`
	if subj != wantSubj {
		t.Fatalf("subject mismatch:\ngot:  %q\nwant: %q", subj, wantSubj)
	}
	if !strings.Contains(body, "ChatGPT and Perplexity") {
		t.Fatalf("body missing formatted assistants: %q", body)
	}
	if !strings.Contains(body, "https://fake-dental.example.com/services") {
		t.Fatalf("body missing page URL: %q", body)
	}
	if strings.Contains(strings.ToLower(body), "unsubscribe") || strings.Contains(strings.ToLower(body), "would rather not hear") {
		t.Fatalf("unsubscribe line must be absent from draft: %q", body)
	}

	// Missing evidence must refuse.
	if _, _, err := Assemble(tmpl, biz, nil, "Vishal Patil", "unsubscribe@example.com"); err == nil {
		t.Fatal("expected refusal when evidence is nil")
	}

	// Seen=true must refuse with exact message.
	seenEv := *ev
	seenEv.Seen = true
	_, _, err = Assemble(tmpl, biz, &seenEv, "Vishal Patil", "unsubscribe@example.com")
	if err == nil || !strings.Contains(err.Error(), "already appears in that answer; the pitch would be false") {
		t.Fatalf("expected seen=yes refusal, got: %v", err)
	}

	// Body > 1200 chars must refuse.
	longBody := biz.Name + " " + ev.PageURL + " " + strings.Repeat("a", 1205)
	if err := ValidateDraft(wantSubj, longBody, biz.Name, false, ev.PageURL, "unsubscribe@example.com"); err == nil {
		t.Fatal("expected refusal for body over 1200 chars")
	}

	// HTML tag must refuse.
	htmlBody := biz.Name + " " + ev.PageURL + " <b>bold</b>"
	if err := ValidateDraft(wantSubj, htmlBody, biz.Name, false, ev.PageURL, "unsubscribe@example.com"); err == nil {
		t.Fatal("expected refusal for HTML tags")
	}
}
