package scraper

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestParseJSONL(t *testing.T) {
	f, err := os.Open(filepath.Join("testdata", "results.jsonl"))
	if err != nil {
		t.Fatalf("open fixture: %v", err)
	}
	defer f.Close()

	entries, badLines, err := ParseJSONL(f)
	if err != nil {
		t.Fatalf("ParseJSONL failed: %v", err)
	}
	if badLines != 1 {
		t.Fatalf("expected 1 bad line, got %d", badLines)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(entries))
	}

	// First entry used web_site with www., uppercase, path, query, fragment.
	if entries[0].Name != "Fake Smile Dental" {
		t.Fatalf("unexpected name: %q", entries[0].Name)
	}
	if entries[0].Website != "https://fake-smile.example.com" {
		t.Fatalf("unexpected website: %q", entries[0].Website)
	}
	if entries[0].WebsiteHost != "fake-smile.example.com" {
		t.Fatalf("unexpected website_host: %q", entries[0].WebsiteHost)
	}
	if entries[0].PlaceID != "fake-place-001" {
		t.Fatalf("unexpected place_id: %q", entries[0].PlaceID)
	}

	// Second entry used website without scheme.
	if entries[1].Name != "Fake Care Orthodontics" {
		t.Fatalf("unexpected name: %q", entries[1].Name)
	}
	if entries[1].Website != "https://fake-care.example.com" {
		t.Fatalf("unexpected website: %q", entries[1].Website)
	}
	if entries[1].WebsiteHost != "fake-care.example.com" {
		t.Fatalf("unexpected website_host: %q", entries[1].WebsiteHost)
	}
}

func TestNormalizeWebsite(t *testing.T) {
	cases := []struct {
		in       string
		wantURL  string
		wantHost string
	}{
		{"https://WWW.Example.com/about?x=1#s", "https://example.com", "example.com"},
		{"http://www.fake-clinic.example.com/contact/", "http://fake-clinic.example.com", "fake-clinic.example.com"},
		{"fake-clinic.example.com/services", "https://fake-clinic.example.com", "fake-clinic.example.com"},
		{"not a valid url", "", ""},
		{"", "", ""},
	}
	for _, tc := range cases {
		u, h := NormalizeWebsite(tc.in)
		if u != tc.wantURL || h != tc.wantHost {
			t.Errorf("NormalizeWebsite(%q) = (%q, %q), want (%q, %q)", tc.in, u, h, tc.wantURL, tc.wantHost)
		}
	}
}

func TestBuildArgs(t *testing.T) {
	got := BuildArgs(RunConfig{
		BinaryPath:  `C:\Tools\gmaps\google-maps-scraper.exe`,
		RunDir:      `C:\Data\runs\1`,
		QueriesPath: `C:\Data\runs\1\queries.txt`,
		ResultsPath: `C:\Data\runs\1\results.jsonl`,
		Depth:       3,
		Concurrency: 2,
	})
	want := []string{
		`C:\Tools\gmaps\google-maps-scraper.exe`,
		"-input", `C:\Data\runs\1\queries.txt`,
		"-json",
		"-results", `C:\Data\runs\1\results.jsonl`,
		"-depth", "3",
		"-c", "2",
		"-lang", "en",
		"-exit-on-inactivity", "3m",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("BuildArgs mismatch:\ngot:  %#v\nwant: %#v", got, want)
	}
}
