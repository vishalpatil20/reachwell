package enrich

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFetchAndExtractSite(t *testing.T) {
	// Fake fixture server, no network.
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html><body>
			<a href="mailto:Hello@Fake-Clinic.example?subject=Hi">Email Us</a>
			<p>Ignore noreply@fake-clinic.example and logo@2x.png and test@example.com</p>
		</body></html>`))
	})
	mux.HandleFunc("/contact", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html><body>
			<p>Reach us at clinic.owner@gmail.com for appointments.</p>
		</body></html>`))
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	f := NewFetcher("unsubscribe@example.com")
	f.PerHostDelay = 0

	res := f.FetchSite(context.Background(), srv.URL)
	if !res.FetchedAny {
		t.Fatal("expected FetchedAny to be true")
	}
	if len(res.Addresses) != 2 {
		t.Fatalf("expected 2 addresses, got %d: %+v", len(res.Addresses), res.Addresses)
	}
	if res.Addresses[0].Email != "hello@fake-clinic.example" || res.Addresses[0].Source != "mailto" {
		t.Fatalf("unexpected first address: %+v", res.Addresses[0])
	}
	if res.Addresses[1].Email != "clinic.owner@gmail.com" || res.Addresses[1].Source != "visible" {
		t.Fatalf("unexpected second address (free-mail found on site must be kept): %+v", res.Addresses[1])
	}

	// Primary selection should prefer websiteHost over gmail.com.
	prim := SelectPrimaryIndex(res.Addresses, "fake-clinic.example")
	if prim != 0 {
		t.Fatalf("expected primary index 0, got %d", prim)
	}
}

func TestGeneratePatternsSkipsFreeMail(t *testing.T) {
	if got := GeneratePatterns("gmail.com"); len(got) != 0 {
		t.Fatalf("expected no patterns on gmail.com, got %+v", got)
	}
	if got := GeneratePatterns("yahoo.co.in"); len(got) != 0 {
		t.Fatalf("expected no patterns on yahoo.co.in, got %+v", got)
	}
	got := GeneratePatterns("fake-clinic.example")
	if len(got) != 3 {
		t.Fatalf("expected 3 patterns, got %d: %+v", len(got), got)
	}
	if got[0].Email != "info@fake-clinic.example" || got[1].Email != "contact@fake-clinic.example" || got[2].Email != "hello@fake-clinic.example" {
		t.Fatalf("unexpected pattern order: %+v", got)
	}
}
