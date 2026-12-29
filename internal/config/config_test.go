package config

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadRejectsSecretsInFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	content := `
data_dir = "` + dir + `"
active_profile = "dedicated"
smtp_password = "secret"

[[profile]]
name = "dedicated"
from_address = "vishal@mail.example.com"
from_name = "Vishal Patil"
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, err := Load(path, nil)
	if err == nil || !strings.Contains(err.Error(), "refused: passwords and keys do not go in config.toml") {
		t.Fatalf("expected secret refusal, got: %v", err)
	}
}

func TestLoadClampsCapsAndDerivesProtectedDomains(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	content := `
data_dir = "` + dir + `"
active_profile = "dedicated"
protected_domains = ["agency.example.com"]

[[profile]]
name = "dedicated"
from_address = "vishal@mail.example.com"
from_name = "Vishal Patil"
reply_to = "vishal@agency.example.com"
daily_cap = 80
per_domain_cap = 5

[[profile]]
name = "agency"
from_address = "vishal@agency.example.com"
from_name = "Vishal Patil"

[[profile]]
name = "personal"
from_address = "vishal@personal.example.com"
from_name = "Vishal Patil"
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	var warn bytes.Buffer
	cfg, warnings, err := Load(path, &warn)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	ded, err := cfg.ProfileByName("dedicated")
	if err != nil {
		t.Fatal(err)
	}
	if ded.DailyCap != 50 {
		t.Fatalf("expected DailyCap clamped to 50, got %d", ded.DailyCap)
	}
	if ded.PerDomainCap != 2 {
		t.Fatalf("expected PerDomainCap clamped to 2, got %d", ded.PerDomainCap)
	}
	if !cfg.DryRun {
		t.Fatal("expected DryRun to default to true")
	}
	if len(warnings) != 2 {
		t.Fatalf("expected 2 clamp warnings, got %v", warnings)
	}

	// Assert derived domains were written back to disk.
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, dom := range []string{"agency.example.com", "mail.example.com", "personal.example.com"} {
		if !strings.Contains(text, dom) {
			t.Fatalf("expected %s to be persisted in config.toml:\n%s", dom, text)
		}
	}
	if !strings.Contains(warn.String(), "config: protected_domains now includes") {
		t.Fatalf("expected protected_domains notice, got: %q", warn.String())
	}
}

func TestLoadRejectsBadProfileNameAndMissingActive(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	content := `
data_dir = "` + dir + `"
active_profile = "dedicated"

[[profile]]
name = "Personal Mail"
from_address = "vishal@example.com"
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, err := Load(path, nil)
	if err == nil || !strings.Contains(err.Error(), "not lowercase letters, digits and hyphens") {
		t.Fatalf("expected profile name error, got: %v", err)
	}
}
