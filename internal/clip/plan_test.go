package clip

import (
	"strings"
	"testing"

	"github.com/vishalpatil20/reachwell/internal/store"
)

func TestPlanScenesAndDurations(t *testing.T) {
	if len(SceneDurationsMS) != 5 {
		t.Fatalf("expected 5 scenes, got %d", len(SceneDurationsMS))
	}
	if TotalDurationMS() != 25000 {
		t.Fatalf("expected total duration 25000 ms, got %d", TotalDurationMS())
	}
	for i, d := range SceneDurationsMS {
		if d < 3000 {
			t.Fatalf("scene %d duration %d ms is shorter than 3000 ms", i, d)
		}
	}

	ev := &store.Evidence{
		ID:           1,
		ProspectID:   12,
		Query:        "best dentist in Indiranagar",
		Assistants:   "chatgpt,perplexity",
		Seen:         false,
		Rivals:       "Fake Rival A, Fake Rival B",
		PageURL:      "https://fake-dental.example.com/services",
		Why:          "the services page never names Indiranagar or implants",
		AIShotPath:   "/tmp/12-ai.png",
		PageShotPath: "/tmp/12-page.png",
		CapturedAt:   "2026-12-29T11:42:00+05:30",
	}
	biz := store.Business{
		Name:        "Fake Dental Studio",
		Area:        "Indiranagar, Bengaluru",
		WebsiteHost: "fake-dental.example.com",
	}

	p, err := BuildPlan(PlanInput{
		ProspectID:    12,
		Business:      biz,
		Evidence:      ev,
		FromName:      "Vishal Patil",
		AgencyName:    "OpenReach",
		AgencyContact: "openreach.example.com",
		OutDir:        "/tmp/clips",
		PublicBaseURL: "https://clips.example.com/",
	})
	if err != nil {
		t.Fatalf("BuildPlan failed: %v", err)
	}
	if len(p.Scenes) != 5 {
		t.Fatalf("expected 5 scenes in plan, got %d", len(p.Scenes))
	}
	if !strings.Contains(strings.ReplaceAll(p.Texts["T_question"], "\n", " "), "best dentist in Indiranagar") {
		t.Fatalf("T_question missing query: %q", p.Texts["T_question"])
	}
	flat := func(s string) string { return strings.ReplaceAll(s, "\n", " ") }
	if !strings.Contains(flat(p.Texts["T_rivals"]), "Fake Rival A") {
		t.Fatalf("T_rivals missing rivals: %q", p.Texts["T_rivals"])
	}
	if !strings.Contains(flat(p.Texts["T_name"]), "Fake Dental Studio") {
		t.Fatalf("T_name missing business name: %q", p.Texts["T_name"])
	}
	if !strings.Contains(flat(p.Texts["T_reason"]), "implants") {
		t.Fatalf("T_reason missing why: %q", p.Texts["T_reason"])
	}
	if !strings.Contains(p.Texts["T_captured"], "2026-12-29") {
		t.Fatalf("T_captured missing capture date: %q", p.Texts["T_captured"])
	}
	if p.MP4URL != "https://clips.example.com/12-2026-12-29.mp4" ||
		p.GIFURL != "https://clips.example.com/12-2026-12-29.gif" ||
		p.PosterURL != "https://clips.example.com/12-2026-12-29.png" {
		t.Fatalf("unexpected URLs: %s, %s, %s", p.MP4URL, p.GIFURL, p.PosterURL)
	}

	// Empty PublicBaseURL produces empty URLs.
	pNoURL, err := BuildPlan(PlanInput{
		ProspectID: 12,
		Business:   biz,
		Evidence:   ev,
		OutDir:     "/tmp/clips",
	})
	if err != nil {
		t.Fatal(err)
	}
	if pNoURL.MP4URL != "" || pNoURL.GIFURL != "" || pNoURL.PosterURL != "" {
		t.Fatalf("expected empty URLs when PublicBaseURL is empty, got %q %q %q", pNoURL.MP4URL, pNoURL.GIFURL, pNoURL.PosterURL)
	}
}
