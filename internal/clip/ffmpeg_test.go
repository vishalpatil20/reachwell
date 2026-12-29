package clip

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/vishalpatil20/reachwell/internal/store"
)

func TestSeenYesAndMissingShotRefusals(t *testing.T) {
	_, err := BuildPlan(PlanInput{
		ProspectID: 12,
		Evidence: &store.Evidence{
			ProspectID: 12,
			Seen:       true,
		},
	})
	if err == nil || !strings.Contains(err.Error(), "already appears in that answer; the video would assert something false") {
		t.Fatalf("expected seen yes refusal, got: %v", err)
	}

	p, err := BuildPlan(PlanInput{
		ProspectID: 12,
		Business:   store.Business{Name: "Fake Dental"},
		Evidence: &store.Evidence{
			ProspectID:   12,
			Query:        "best dentist",
			Assistants:   "chatgpt",
			Seen:         false,
			Rivals:       "Fake Rival",
			Why:          "missing area",
			AIShotPath:   "/nonexistent/12-ai.png",
			PageShotPath: "/nonexistent/12-page.png",
			CapturedAt:   "2026-12-29T10:00:00+05:30",
		},
		OutDir: t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = Render(context.Background(), RenderInput{
		Plan:       p,
		FFmpegPath: "ffmpeg",
		FontPath:   "/usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf",
		OutDir:     t.TempDir(),
	})
	if err == nil || !strings.Contains(err.Error(), "/nonexistent/12-ai.png") {
		t.Fatalf("expected missing screenshot refusal naming path, got: %v", err)
	}
}

func TestMP4GIFPosterArgvAndFilterGraph(t *testing.T) {
	workDir := t.TempDir()
	ev := &store.Evidence{
		ProspectID:   12,
		Query:        "best dentist in Indiranagar",
		Assistants:   "chatgpt,perplexity",
		Seen:         false,
		Rivals:       "Smile Care, 32 Pearls",
		PageURL:      "https://fake-dental.example.com/services",
		Why:          "the services page never names Indiranagar or implants",
		AIShotPath:   "/tmp/12-ai.png",
		PageShotPath: "/tmp/12-page.png",
		CapturedAt:   "2026-12-29T11:42:00+05:30",
	}
	p, err := BuildPlan(PlanInput{
		ProspectID:    12,
		Business:      store.Business{Name: "Fake Dental Studio", Area: "Indiranagar, Bengaluru"},
		Evidence:      ev,
		FromName:      "Vishal Patil",
		AgencyName:    "OpenReach",
		AgencyContact: "openreach.example.com",
		OutDir:        workDir,
		PublicBaseURL: "https://clips.example.com",
	})
	if err != nil {
		t.Fatal(err)
	}

	textFiles, err := WriteTextFiles(workDir, p)
	if err != nil {
		t.Fatal(err)
	}
	for k, fp := range textFiles {
		if _, err := os.Stat(fp); err != nil {
			t.Fatalf("expected text file %s (%s) to exist: %v", k, fp, err)
		}
	}
	endCardBytes, err := os.ReadFile(textFiles["T_captured"])
	if err != nil || !strings.Contains(string(endCardBytes), "2026-12-29") {
		t.Fatalf("end card text file missing capture date: %q", string(endCardBytes))
	}

	argv := BuildMP4Args("ffmpeg", p, "/usr/share/fonts/test.ttf", textFiles, p.MP4Path)
	inputCount := 0
	filterCount := 0
	var graph string
	for i := 0; i < len(argv); i++ {
		if argv[i] == "-i" {
			inputCount++
		}
		if argv[i] == "-filter_complex" && i+1 < len(argv) {
			filterCount++
			graph = argv[i+1]
		}
	}
	if inputCount != 5 {
		t.Fatalf("expected 5 inputs, got %d", inputCount)
	}
	if filterCount != 1 {
		t.Fatalf("expected 1 -filter_complex arg, got %d", filterCount)
	}
	if !strings.Contains(graph, "concat=n=5") {
		t.Fatalf("graph missing concat=n=5")
	}
	if strings.Count(graph, "zoompan=") != 2 {
		t.Fatalf("expected 2 zoompan filters, got %d", strings.Count(graph, "zoompan="))
	}
	if strings.Count(graph, "setsar=1") < 5 {
		t.Fatalf("expected setsar=1 on all 5 branches, got %d", strings.Count(graph, "setsar=1"))
	}
	if strings.Count(graph, "format=yuv420p") != 5 {
		t.Fatalf("expected format=yuv420p 5 times, got %d", strings.Count(graph, "format=yuv420p"))
	}
	if strings.Count(graph, "drawtext=") != strings.Count(graph, "expansion=none") {
		t.Fatalf("every drawtext must carry expansion=none")
	}

	// GIF pass 1 and pass 2 (retry)
	gif1 := strings.Join(BuildGIFArgs("ffmpeg", p.MP4Path, p.GIFPath, false), " ")
	for _, want := range []string{"-ss 3.0", "-t 5", "scale=600:-1", "max_colors=128", "-loop 0"} {
		if !strings.Contains(gif1, want) {
			t.Fatalf("gif pass 1 missing %q: %s", want, gif1)
		}
	}
	gif2 := strings.Join(BuildGIFArgs("ffmpeg", p.MP4Path, p.GIFPath, true), " ")
	for _, want := range []string{"fps=10", "max_colors=96"} {
		if !strings.Contains(gif2, want) {
			t.Fatalf("gif retry pass missing %q: %s", want, gif2)
		}
	}

	// Poster pass
	poster := strings.Join(BuildPosterArgs("ffmpeg", p.MP4Path, p.PosterPath), " ")
	for _, want := range []string{"-ss 1.0", "-frames:v 1"} {
		if !strings.Contains(poster, want) {
			t.Fatalf("poster pass missing %q: %s", want, poster)
		}
	}
}

func TestGIFRetryAndRefusalOver500KB(t *testing.T) {
	calls := 0
	fakeRun := func(_ context.Context, argv []string) (string, string, error) {
		calls++
		return "", "", nil
	}
	fakeStat := func(_ string) (int64, error) {
		return 640 * 1024, nil // 640 KB
	}

	_, err := RenderGIFWithRetry(context.Background(), "ffmpeg", "/tmp/in.mp4", "/tmp/out.gif.part", fakeRun, fakeStat)
	if calls != 2 {
		t.Fatalf("expected exactly 2 passes (1 initial + 1 retry), got %d", calls)
	}
	if err == nil || !strings.Contains(err.Error(), "640 KB") || !strings.Contains(err.Error(), "500 KB") {
		t.Fatalf("expected refusal naming 640 KB and 500 KB, got: %v", err)
	}
}

func TestStillGIFArgsComposeFromTheAnswerShot(t *testing.T) {
	argv := strings.Join(BuildStillGIFArgs("ffmpeg", "/tmp/12-ai.png", "/tmp/font.ttf", "/tmp/T_rivals.txt", "/tmp/out.gif", false), " ")
	for _, want := range []string{
		"-i /tmp/12-ai.png",
		"scale=600:1067",
		"textfile=/tmp/T_rivals.txt",
		"fps=12",
		"max_colors=128",
		"-t 5",
		"-loop 0",
	} {
		if !strings.Contains(argv, want) {
			t.Fatalf("still gif pass missing %q: %s", want, argv)
		}
	}
	retry := strings.Join(BuildStillGIFArgs("ffmpeg", "/tmp/12-ai.png", "/tmp/font.ttf", "/tmp/T_rivals.txt", "/tmp/out.gif", true), " ")
	for _, want := range []string{"fps=10", "max_colors=96"} {
		if !strings.Contains(retry, want) {
			t.Fatalf("still gif retry missing %q: %s", want, retry)
		}
	}
}

func TestRenderGIFFallsBackToTheStillComposition(t *testing.T) {
	var runs [][]string
	run := func(_ context.Context, argv []string) (string, string, error) {
		runs = append(runs, argv)
		return "", "", nil
	}
	// The clip frames overshoot the cap; the still composition fits.
	stat := func(path string) (int64, error) {
		for _, argv := range runs {
			if strings.Contains(strings.Join(argv, " "), "-i /tmp/12-ai.png") {
				return 180 * 1024, nil
			}
		}
		return 640 * 1024, nil
	}
	plan := &Plan{
		ProspectID: 12,
		MP4Path:    "/tmp/12.mp4",
		GIFPath:    "/tmp/12.gif",
		AIShotPath: "/tmp/12-ai.png",
		Texts:      map[string]string{"T_rivals": "Shown by ChatGPT: Rival"},
	}
	n, err := RenderGIF(context.Background(), GIFInput{
		Plan:       plan,
		FFmpegPath: "ffmpeg",
		FontPath:   "/tmp/font.ttf",
		OutPath:    "/tmp/12.gif.part",
		TextFiles:  map[string]string{"T_rivals": "/tmp/T_rivals.txt"},
		Run:        run,
		Stat:       stat,
	})
	if err != nil {
		t.Fatalf("expected the still composition to save the render: %v", err)
	}
	if n != 180*1024 {
		t.Fatalf("expected the still size, got %d", n)
	}
	if len(runs) != 3 {
		t.Fatalf("expected 2 clip passes then 1 still pass, got %d runs", len(runs))
	}
	if !strings.Contains(strings.Join(runs[2], " "), "/tmp/T_rivals.txt") {
		t.Fatalf("third pass must be the still composition, got %v", runs[2])
	}
}

func TestRenderGIFRefusesWhenEveryPassIsTooBig(t *testing.T) {
	run := func(_ context.Context, argv []string) (string, string, error) { return "", "", nil }
	stat := func(string) (int64, error) { return 640 * 1024, nil }
	plan := &Plan{ProspectID: 12, MP4Path: "/tmp/12.mp4", AIShotPath: "/tmp/12-ai.png"}

	_, err := RenderGIF(context.Background(), GIFInput{
		Plan:       plan,
		FFmpegPath: "ffmpeg",
		FontPath:   "/tmp/font.ttf",
		OutPath:    t.TempDir() + "/out.gif.part",
		TextFiles:  map[string]string{"T_rivals": "/tmp/T_rivals.txt"},
		Run:        run,
		Stat:       stat,
	})
	if err == nil || !strings.Contains(err.Error(), "500 KB") {
		t.Fatalf("expected a refusal naming the 500 KB cap, got: %v", err)
	}
}
