package web

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vishalpatil20/reachwell/internal/config"
	"github.com/vishalpatil20/reachwell/internal/store"
)

func setupTestServer(t *testing.T) (*Server, *store.Store, string) {
	t.Helper()
	dir := t.TempDir()
	loc, _ := time.LoadLocation("Asia/Kolkata")
	st, err := store.Open(filepath.Join(dir, "test.db"), loc)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	cfg := config.Defaults()
	cfg.DataDir = dir
	cfg.DBPath = filepath.Join(dir, "test.db")
	cfg.ScreenshotDir = filepath.Join(dir, "screenshots")
	cfg.ClipOutDir = filepath.Join(dir, "clips")
	cfg.UnsubscribeAddress = "unsubscribe@outreach.example.com"
	cfg.ProtectedDomains = []string{"agency.example.com"}
	cfg.Profiles = []config.Profile{
		{
			Name:         "dedicated",
			FromAddress:  "vishal@outreach.example.com",
			FromName:     "Vishal Patil",
			ReplyTo:      "vishal@agency.example.com",
			DailyCap:     20,
			PerDomainCap: 1,
		},
	}

	up, err := st.UpsertBusinessAndProspect(store.Business{
		PlaceID:     "fake-web-1",
		Name:        "Fake Dental Studio",
		Category:    "dentist",
		Area:        "Indiranagar, Bengaluru",
		Website:     "https://fake-dental.example.com",
		WebsiteHost: "fake-dental.example.com",
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	cid, _, err := st.InsertContact(store.Contact{
		ProspectID: up.ProspectID,
		Email:      "info@fake-dental.example.com",
		Source:     "mailto",
		IsPrimary:  true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateContactVerification(cid, "valid", "250 OK", "mx.example.com"); err != nil {
		t.Fatal(err)
	}
	_ = st.UpdateProspectState(up.ProspectID, "verified", "")

	return NewServer(&cfg, st), st, dir
}

func TestWebStudioEndToEnd(t *testing.T) {
	srv, _, dir := setupTestServer(t)

	// 1. Index HTML serves cleanly
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Reachwell Studio") {
		t.Fatalf("GET / failed: code=%d", rec.Code)
	}

	// 2. Status & prospects list
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/status", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/status failed: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/prospects", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Fake Dental Studio") {
		t.Fatalf("GET /api/prospects failed: %d %s", rec.Code, rec.Body.String())
	}

	// 3. Save evidence with two >=20KiB fake PNGs
	aiShot := filepath.Join(dir, "ai.png")
	pgShot := filepath.Join(dir, "page.png")
	_ = os.WriteFile(aiShot, bytes.Repeat([]byte("a"), 25*1024), 0o644)
	_ = os.WriteFile(pgShot, bytes.Repeat([]byte("b"), 25*1024), 0o644)

	evBody, _ := json.Marshal(map[string]any{
		"query":          "best dentist in Indiranagar",
		"assistants":     "chatgpt,perplexity",
		"seen":           false,
		"rivals":         "Smile Care, 32 Pearls",
		"page_url":       "https://fake-dental.example.com/services",
		"why":            "the services page never names Indiranagar or implants",
		"ai_shot_path":   aiShot,
		"page_shot_path": pgShot,
		"render_clip":    false,
	})
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/prospects/1/evidence", bytes.NewReader(evBody)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST evidence failed: %d %s", rec.Code, rec.Body.String())
	}

	// 4. Write template draft
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/prospects/1/write", strings.NewReader(`{"mode":"template"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST write failed: %d %s", rec.Code, rec.Body.String())
	}

	// 5. Approve draft
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/prospects/1/decide", strings.NewReader(`{"state":"approved"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST decide failed: %d %s", rec.Code, rec.Body.String())
	}

	// 6. Dry-run send returns preview
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/prospects/1/send", strings.NewReader(`{"profile":"dedicated","live":false}`)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"mode":"dry_run"`) {
		t.Fatalf("POST dry-run send failed: %d %s", rec.Code, rec.Body.String())
	}

	// 7. Live send without exact SEND FOR REAL refuses
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/prospects/1/send", strings.NewReader(`{"profile":"dedicated","live":true,"confirmation":"yes"}`)))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "refused:") {
		t.Fatalf("expected live send refusal without SEND FOR REAL, got: %d %s", rec.Code, rec.Body.String())
	}
}
