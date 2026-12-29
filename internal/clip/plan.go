package clip

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/vishalpatil20/reachwell/internal/config"
	"github.com/vishalpatil20/reachwell/internal/store"
	"github.com/vishalpatil20/reachwell/internal/write"
)

// SceneDurationsMS holds the exact durations (ms) of the five clip scenes.
// No other place in the codebase holds scene durations.
var SceneDurationsMS = []int{3000, 7000, 6000, 6000, 3000}

// TotalDurationMS returns the sum of all scene durations.
func TotalDurationMS() int {
	sum := 0
	for _, d := range SceneDurationsMS {
		sum += d
	}
	return sum
}

// Scene describes one scene in the 25-second vertical clip.
type Scene struct {
	Index      int
	Name       string
	DurationMS int
	TextKeys   []string
}

// PlanInput holds the inputs required to construct a clip Plan.
type PlanInput struct {
	ProspectID    int64
	Business      store.Business
	Evidence      *store.Evidence
	FromName      string
	AgencyName    string
	AgencyContact string
	OutDir        string
	PublicBaseURL string
}

// Plan holds all deterministic scene metadata, text payloads, file paths, and URLs.
type Plan struct {
	ProspectID   int64
	CapturedDate string
	BaseName     string
	AIShotPath   string
	PageShotPath string
	MP4Path      string
	GIFPath      string
	PosterPath   string
	MP4URL       string
	GIFURL       string
	PosterURL    string
	Scenes       []Scene
	Texts        map[string]string
}

// BuildPlan validates the evidence state and computes all five scenes, text
// contents, output paths, and public URLs.
func BuildPlan(in PlanInput) (*Plan, error) {
	if in.Evidence == nil {
		return nil, &config.RefusedError{
			Reason: fmt.Sprintf("prospect %d has no evidence record", in.ProspectID),
		}
	}
	if in.Evidence.Seen {
		return nil, &config.RefusedError{
			Reason: fmt.Sprintf("prospect %d already appears in that answer; the video would assert something false", in.ProspectID),
		}
	}

	capturedDate := strings.TrimSpace(in.Evidence.CapturedAt)
	if len(capturedDate) >= 10 {
		capturedDate = capturedDate[:10]
	}
	if capturedDate == "" {
		capturedDate = "undated"
	}

	baseName := fmt.Sprintf("%d-%s", in.ProspectID, capturedDate)
	mp4Name := baseName + ".mp4"
	gifName := baseName + ".gif"
	posterName := baseName + ".png"

	var mp4URL, gifURL, posterURL string
	if base := strings.TrimRight(strings.TrimSpace(in.PublicBaseURL), "/"); base != "" {
		mp4URL = base + "/" + mp4Name
		gifURL = base + "/" + gifName
		posterURL = base + "/" + posterName
	}

	assistants, err := write.FormatAssistants(in.Evidence.Assistants)
	if err != nil {
		assistants = in.Evidence.Assistants
	}

	who := strings.TrimSpace(in.FromName)
	if ag := strings.TrimSpace(in.AgencyName); ag != "" {
		if who != "" {
			who = who + " · " + ag
		} else {
			who = ag
		}
	}

	texts := map[string]string{
		"T_question":       wrapCaption(fmt.Sprintf("%q", strings.TrimSpace(in.Evidence.Query)), 28),
		"T_area":           wrapCaption(strings.TrimSpace(in.Business.Area), 34),
		"T_captured_small": "Captured " + capturedDate,
		"T_rivals":         wrapCaption("Shown by "+assistants+": "+strings.TrimSpace(in.Evidence.Rivals), 38),
		"T_name":           wrapCaption(strings.TrimSpace(in.Business.Name), 24),
		"T_notseen":        wrapCaption("Did not appear in that answer", 34),
		"T_reason":         wrapCaption(strings.TrimSpace(in.Evidence.Why), 38),
		"T_who":            wrapCaption(who, 28),
		"T_contact":        wrapCaption(strings.TrimSpace(in.AgencyContact), 36),
		"T_captured":       "Captured " + capturedDate,
	}

	scenes := []Scene{
		{Index: 0, Name: "title", DurationMS: SceneDurationsMS[0], TextKeys: []string{"T_question", "T_area", "T_captured_small"}},
		{Index: 1, Name: "ai_shot", DurationMS: SceneDurationsMS[1], TextKeys: []string{"T_rivals"}},
		{Index: 2, Name: "name_card", DurationMS: SceneDurationsMS[2], TextKeys: []string{"T_name", "T_notseen"}},
		{Index: 3, Name: "page_shot", DurationMS: SceneDurationsMS[3], TextKeys: []string{"T_reason"}},
		{Index: 4, Name: "end_card", DurationMS: SceneDurationsMS[4], TextKeys: []string{"T_who", "T_contact", "T_captured"}},
	}

	return &Plan{
		ProspectID:   in.ProspectID,
		CapturedDate: capturedDate,
		BaseName:     baseName,
		AIShotPath:   in.Evidence.AIShotPath,
		PageShotPath: in.Evidence.PageShotPath,
		MP4Path:      filepath.Join(in.OutDir, mp4Name),
		GIFPath:      filepath.Join(in.OutDir, gifName),
		PosterPath:   filepath.Join(in.OutDir, posterName),
		MP4URL:       mp4URL,
		GIFURL:       gifURL,
		PosterURL:    posterURL,
		Scenes:       scenes,
		Texts:        texts,
	}, nil
}

func wrapCaption(s string, maxLine int) string {
	words := strings.Fields(s)
	if len(words) == 0 {
		return ""
	}
	var lines []string
	cur := words[0]
	for _, w := range words[1:] {
		if len(cur)+1+len(w) <= maxLine {
			cur += " " + w
		} else {
			lines = append(lines, cur)
			cur = w
		}
	}
	lines = append(lines, cur)
	return strings.Join(lines, "\n")
}
