package config

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadRejectsPasswordsInFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	content := `
data_dir = "` + filepath.ToSlash(dir) + `"
smtp_password = "secret"
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, err := Load(path, nil)
	if err == nil {
		t.Fatal("expected error when smtp_password is in config.toml")
	}
	if !strings.Contains(err.Error(), "refused: passwords do not go in config.toml") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestLoadClampsCapsAndDefaultsDryRun(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	content := `
data_dir = "` + filepath.ToSlash(dir) + `"
from_address = "vishal@example.com"
daily_cap = 99
per_domain_cap = 5
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	var warn bytes.Buffer
	cfg, warnings, err := Load(path, &warn)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if cfg.DailyCap != 50 {
		t.Fatalf("expected DailyCap 50, got %d", cfg.DailyCap)
	}
	if cfg.PerDomainCap != 2 {
		t.Fatalf("expected PerDomainCap 2, got %d", cfg.PerDomainCap)
	}
	if !cfg.DryRun {
		t.Fatal("expected DryRun to default to true")
	}
	if cfg.ProbeFrom != "vishal@example.com" {
		t.Fatalf("expected ProbeFrom to default to from_address, got %q", cfg.ProbeFrom)
	}
	if len(warnings) != 2 {
		t.Fatalf("expected 2 warnings, got %v", warnings)
	}
	if !strings.Contains(warn.String(), "warning: daily_cap clamped to 50") {
		t.Fatalf("missing daily_cap warning: %q", warn.String())
	}
	if !strings.Contains(warn.String(), "warning: per_domain_cap clamped to 2") {
		t.Fatalf("missing per_domain_cap warning: %q", warn.String())
	}
}

func TestLoadEnvOverrides(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	content := `
scraper_path = "C:\\old\\scraper.exe"
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvScraperPath(), "/custom/scraper")
	t.Setenv(EnvDataDir(), dir)

	cfg, _, err := Load(path, nil)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if cfg.ScraperPath != "/custom/scraper" {
		t.Fatalf("expected env override for scraper_path, got %q", cfg.ScraperPath)
	}
	if cfg.DataDir != dir {
		t.Fatalf("expected env override for data_dir, got %q", cfg.DataDir)
	}
}
