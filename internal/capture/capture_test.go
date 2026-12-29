package capture

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeFile(t *testing.T, path string, size int, mod time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, bytes.Repeat([]byte("x"), size), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, mod, mod); err != nil {
		t.Fatal(err)
	}
}

func TestSearchDirsSkipsTheDestinationAndMissingDirs(t *testing.T) {
	home := t.TempDir()
	dest := filepath.Join(home, "config", "reachwell", "screenshots")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	shots := filepath.Join(home, "Pictures", "Screenshots")
	if err := os.MkdirAll(shots, 0o755); err != nil {
		t.Fatal(err)
	}
	extra := filepath.Join(home, "elsewhere")
	if err := os.MkdirAll(extra, 0o755); err != nil {
		t.Fatal(err)
	}

	got := SearchDirs(home, "", dest, []string{extra, filepath.Join(home, "no-such-dir")})

	if len(got) == 0 || got[0] != extra {
		t.Fatalf("extra dir must be searched first, got %v", got)
	}
	for _, dir := range got {
		if dir == dest {
			t.Fatalf("destination dir must never be searched: %v", got)
		}
	}
	found := false
	for _, dir := range got {
		if dir == shots {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected ~/Pictures/Screenshots in %v", got)
	}
}

func TestDiscoverNewestFirstAndImagesOnly(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	writeFile(t, filepath.Join(dir, "old.png"), 40<<10, now.Add(-2*time.Hour))
	writeFile(t, filepath.Join(dir, "new.jpg"), 40<<10, now.Add(-1*time.Minute))
	writeFile(t, filepath.Join(dir, "notes.txt"), 100, now)
	writeFile(t, filepath.Join(dir, "nested", "inner.png"), 40<<10, now)

	found, read := Discover([]string{dir}, 8)

	if len(read) != 1 || read[0] != dir {
		t.Fatalf("expected to read %s, got %v", dir, read)
	}
	if len(found) != 2 {
		t.Fatalf("expected 2 image candidates, got %d: %v", len(found), found)
	}
	if filepath.Base(found[0].Path) != "new.jpg" {
		t.Fatalf("newest must come first, got %s", found[0].Path)
	}
	if filepath.Base(found[1].Path) != "old.png" {
		t.Fatalf("second must be the older shot, got %s", found[1].Path)
	}
}

func TestDiscoverRespectsLimitAndDedupes(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	for i := 0; i < 6; i++ {
		writeFile(t, filepath.Join(dir, string(rune('a'+i))+".png"), 30<<10, now.Add(-time.Duration(i)*time.Minute))
	}
	found, _ := Discover([]string{dir, dir}, 3)
	if len(found) != 3 {
		t.Fatalf("expected 3 candidates, got %d", len(found))
	}
}

func TestPrompterUsesDefaultsAndAcceptsLastLineWithoutNewline(t *testing.T) {
	var out bytes.Buffer
	p := NewPrompter(strings.NewReader("\nchatgpt, perplexity"), &out)

	got, err := p.Ask("query", "best dentist in Indiranagar")
	if err != nil {
		t.Fatal(err)
	}
	if got != "best dentist in Indiranagar" {
		t.Fatalf("empty line must take the default, got %q", got)
	}
	got, err = p.Ask("assistants", "")
	if err != nil {
		t.Fatalf("a final line without a newline is still an answer: %v", err)
	}
	if got != "chatgpt, perplexity" {
		t.Fatalf("got %q", got)
	}
}

func TestPrompterAskValidRetriesWithTheReason(t *testing.T) {
	var out bytes.Buffer
	p := NewPrompter(strings.NewReader("way too long\nfine now\n"), &out)

	got, err := p.AskValid("why", "", func(s string) error {
		if s == "way too long" {
			return errors.New("cut it down")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got != "fine now" {
		t.Fatalf("got %q", got)
	}
	if !strings.Contains(out.String(), "cut it down") {
		t.Fatalf("the rejection reason must be shown, got %q", out.String())
	}
}

func TestPrompterChooseRejectsOutOfRange(t *testing.T) {
	var out bytes.Buffer
	p := NewPrompter(strings.NewReader("9\n2\n"), &out)

	idx, err := p.Choose("which one", 3, 0)
	if err != nil {
		t.Fatal(err)
	}
	if idx != 1 {
		t.Fatalf("expected index 1, got %d", idx)
	}
	if !strings.Contains(out.String(), "between 1 and 3") {
		t.Fatalf("expected a range hint, got %q", out.String())
	}
}

func TestPrompterReportsEndOfInputInsteadOfGuessing(t *testing.T) {
	var out bytes.Buffer
	p := NewPrompter(strings.NewReader(""), &out)

	if _, err := p.Ask("query", ""); !errors.Is(err, ErrNoInput) {
		t.Fatalf("expected ErrNoInput, got %v", err)
	}
}

func TestPrompterConfirm(t *testing.T) {
	var out bytes.Buffer
	p := NewPrompter(strings.NewReader("\nno\n"), &out)

	got, err := p.Confirm("appeared", true)
	if err != nil {
		t.Fatal(err)
	}
	if !got {
		t.Fatal("empty line must take the default")
	}
	got, err = p.Confirm("appeared", true)
	if err != nil {
		t.Fatal(err)
	}
	if got {
		t.Fatal("no must mean no")
	}
}

func TestDestNameKeepsKindDateAndExtension(t *testing.T) {
	if got := DestName(12, KindAI, "2026-12-29", "/home/v/Pictures/Screenshot.PNG"); got != "12-ai-2026-12-29.png" {
		t.Fatalf("got %q", got)
	}
	if got := DestName(7, KindPage, "2026-01-02", "/tmp/a.JPEG"); got != "7-page-2026-01-02.jpg" {
		t.Fatalf("got %q", got)
	}
}

func TestCopyShotCopiesBytesAndDoesNotOverwriteOlderDates(t *testing.T) {
	srcDir := t.TempDir()
	destDir := filepath.Join(t.TempDir(), "screenshots")
	first := filepath.Join(srcDir, "one.png")
	writeFile(t, first, 25<<10, time.Now())

	dest, err := CopyShot(first, destDir, 12, KindAI, "2026-12-29")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(dest) != "12-ai-2026-12-29.png" {
		t.Fatalf("unexpected destination %s", dest)
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(first)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("copy is not byte identical")
	}

	// A second capture on another day writes a second file.
	second := filepath.Join(srcDir, "two.png")
	writeFile(t, second, 30<<10, time.Now())
	dest2, err := CopyShot(second, destDir, 12, KindAI, "2026-12-30")
	if err != nil {
		t.Fatal(err)
	}
	if dest2 == dest {
		t.Fatalf("a later capture must not overwrite %s", dest)
	}
	if _, err := os.Stat(dest); err != nil {
		t.Fatalf("the earlier copy must survive: %v", err)
	}
}

func TestCopyShotRefusesMissingSource(t *testing.T) {
	if _, err := CopyShot(filepath.Join(t.TempDir(), "nope.png"), t.TempDir(), 1, KindAI, "2026-12-29"); err == nil {
		t.Fatal("expected an error for a missing source")
	}
}
