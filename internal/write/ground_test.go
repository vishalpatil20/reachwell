package write

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fakeRecord() Record {
	return Record{
		BusinessName:  "Fake Dental Studio",
		Category:      "dentist",
		Area:          "Indiranagar, Bengaluru",
		Address:       "100 Fake Road, Indiranagar",
		WebsiteHost:   "fake-dental.example.com",
		Rating:        "4.6",
		ReviewCount:   "128",
		Query:         "best dentist in Indiranagar",
		Assistants:    "ChatGPT, Perplexity",
		Rivals:        "Smile Care, 32 Pearls",
		PageURL:       "https://fake-dental.example.com/services",
		Why:           "the services page never names Indiranagar or implants",
		Captured:      "2026-12-29",
		FromName:      "Vishal Patil",
		AgencyName:    "OpenReach",
		AgencyContact: "openreach.example.com",
		Unsubscribe:   UnsubscribeLine,
	}
}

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

func TestGroundTable(t *testing.T) {
	rec := fakeRecord()
	cleanSubj := `Fake Dental Studio and "best dentist in Indiranagar"`
	cleanBody := "Hi,\n\nI asked ChatGPT and Perplexity for the best dentist in Indiranagar. Smile Care and 32 Pearls came up. Fake Dental Studio did not.\n\nThe reason is on your site: https://fake-dental.example.com/services. the services page never names Indiranagar or implants.\n\nVishal Patil\n\n" + UnsubscribeLine

	t.Run("clean draft passes", func(t *testing.T) {
		res := Ground(cleanSubj, cleanBody, rec)
		if !res.OK || len(res.Tokens) != 0 {
			t.Fatalf("expected clean draft to pass, got %+v", res)
		}
	})

	t.Run("unlisted competitor fails", func(t *testing.T) {
		body := strings.Replace(cleanBody, "Smile Care", "Nirvana Dental", 1)
		res := Ground(cleanSubj, body, rec)
		if res.OK || len(res.Tokens) != 1 || res.Tokens[0].Text != "Nirvana Dental" || res.Tokens[0].Kind != "name" {
			t.Fatalf("expected single name token 'Nirvana Dental', got %+v", res)
		}
	})

	t.Run("listed rival passes", func(t *testing.T) {
		res := Ground(cleanSubj, cleanBody, rec)
		if !res.OK {
			t.Fatalf("expected listed rival to pass, got %+v", res)
		}
	})

	t.Run("invented 42% fails as number", func(t *testing.T) {
		body := cleanBody + "\nMost clinics lose 42% of searches."
		res := Ground(cleanSubj, body, rec)
		if res.OK || len(res.Tokens) != 1 || res.Tokens[0].Text != "42%" || res.Tokens[0].Kind != "number" {
			t.Fatalf("expected number token '42%%', got %+v", res)
		}
	})

	t.Run("business rating 4.6 passes", func(t *testing.T) {
		body := cleanBody + "\nYour clinic holds a 4.6 rating with 128 reviews."
		res := Ground(cleanSubj, body, rec)
		if !res.OK {
			t.Fatalf("expected rating 4.6 and review count 128 to pass, got %+v", res)
		}
	})

	t.Run("misspelled business name fails", func(t *testing.T) {
		body := strings.Replace(cleanBody, "Fake Dental Studio", "Fakke Dental Studio", 1)
		res := Ground(cleanSubj, body, rec)
		if res.OK || len(res.Tokens) == 0 || !strings.Contains(res.Tokens[0].Text, "Fakke") {
			t.Fatalf("expected misspelled business name to fail, got %+v", res)
		}
	})

	t.Run("greeting and unsubscribe never reported", func(t *testing.T) {
		res := Ground(cleanSubj, "Hi,\n\nFake Dental Studio.\n\n"+UnsubscribeLine, rec)
		if !res.OK {
			t.Fatalf("expected Hi, and unsubscribe line exempt, got %+v", res)
		}
	})

	t.Run("every field of Record contributes to corpus", func(t *testing.T) {
		r := Record{
			BusinessName:  "AlphaClinic",
			Category:      "Orthodontist",
			Area:          "Koramangala",
			Address:       "MapleStreet",
			WebsiteHost:   "alphaclinic.example.com",
			Rating:        "4.9",
			ReviewCount:   "215",
			Query:         "BracesSpecialist",
			Assistants:    "Perplexity",
			Rivals:        "BetaCare",
			PageURL:       "https://alphaclinic.example.com/Invisalign",
			Why:           "MissingSchema",
			Captured:      "2026-12-29",
			FromName:      "Vishal",
			AgencyName:    "OpenReach",
			AgencyContact: "openreach.example.com",
			Unsubscribe:   UnsubscribeLine,
		}
		probeTokens := []string{
			"AlphaClinic", "Orthodontist", "Koramangala", "MapleStreet",
			"4.9", "215", "BracesSpecialist", "Perplexity", "BetaCare",
			"Invisalign", "MissingSchema", "2026-12-29", "Vishal", "OpenReach",
		}
		for _, tok := range probeTokens {
			res := Ground("AlphaClinic", "Hi,\n\n"+tok+"\n\n"+UnsubscribeLine, r)
			if !res.OK {
				t.Errorf("expected token %q from Record to be grounded, got %+v", tok, res.Tokens)
			}
		}
	})
}

func TestTemplateGolden(t *testing.T) {
	tmpl, err := LoadTemplate("")
	if err != nil {
		t.Fatal(err)
	}
	rec := fakeRecord()
	raw, err := RenderTemplate(tmpl, rec)
	if err != nil {
		t.Fatal(err)
	}
	checked, gRes, err := CheckAndNormalize(raw, rec, false)
	if err != nil {
		t.Fatalf("CheckAndNormalize failed: %v", err)
	}
	if !gRes.OK {
		t.Fatalf("expected grounding pass, got %+v", gRes)
	}
	if !strings.Contains(checked.Body, UnsubscribeLine) {
		t.Fatalf("expected unsubscribe line in body")
	}
}

func TestWriteDoesNotImportSend(t *testing.T) {
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", nil, parser.ImportsOnly)
	if err != nil {
		t.Fatalf("parse internal/write: %v", err)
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
