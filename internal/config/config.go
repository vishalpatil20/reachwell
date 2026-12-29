package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

const appName = "reachwell"

// AppName returns the canonical lowercase product name.
func AppName() string {
	return appName
}

// DisplayName returns the capitalized product name.
func DisplayName() string {
	if appName == "" {
		return ""
	}
	return strings.ToUpper(appName[:1]) + appName[1:]
}

// EnvPrefix returns the uppercase environment variable prefix.
func EnvPrefix() string {
	return strings.ToUpper(appName)
}

func EnvSMTPPassword() string { return EnvPrefix() + "_SMTP_PASSWORD" }
func EnvIMAPPassword() string { return EnvPrefix() + "_IMAP_PASSWORD" }
func EnvScraperPath() string  { return EnvPrefix() + "_SCRAPER_PATH" }
func EnvDataDir() string      { return EnvPrefix() + "_DATA_DIR" }

// RefusedError represents a policy or configuration refusal (exit code 1).
type RefusedError struct {
	Reason string
}

func (e *RefusedError) Error() string {
	return "refused: " + e.Reason
}

// Config holds all configuration loaded from config.toml and environment overrides.
// Passwords are never fields in Config; they are read from environment variables.
type Config struct {
	DataDir            string   `toml:"data_dir"`
	DBPath             string   `toml:"db_path"`
	ScraperPath        string   `toml:"scraper_path"`
	ScraperDepth       int      `toml:"scraper_depth"`
	ScraperConcurrency int      `toml:"scraper_concurrency"`
	Timezone           string   `toml:"timezone"`

	FromAddress        string   `toml:"from_address"`
	FromName           string   `toml:"from_name"`
	ProbeFrom          string   `toml:"probe_from"`
	ProtectedDomains   []string `toml:"protected_domains"`
	UnsubscribeAddress string   `toml:"unsubscribe_address"`

	SMTPHost     string `toml:"smtp_host"`
	SMTPPort     int    `toml:"smtp_port"`
	SMTPSecurity string `toml:"smtp_security"`
	SMTPUsername string `toml:"smtp_username"`

	IMAPHost    string `toml:"imap_host"`
	IMAPPort    int    `toml:"imap_port"`
	IMAPMailbox string `toml:"imap_mailbox"`

	DailyCap        int    `toml:"daily_cap"`
	PerDomainCap    int    `toml:"per_domain_cap"`
	DryRun          bool   `toml:"dry_run"`
	SendWindowStart string `toml:"send_window_start"`
	SendWindowEnd   string `toml:"send_window_end"`
	WeekdaysOnly    bool   `toml:"weekdays_only"`
	MinGapSeconds   int    `toml:"min_gap_seconds"`
}

// DefaultDataDir returns the default data directory (%AppData%\Reachwell on Windows).
func DefaultDataDir() string {
	if v := strings.TrimSpace(os.Getenv(EnvDataDir())); v != "" {
		return v
	}
	base, err := os.UserConfigDir()
	if err != nil || base == "" {
		return DisplayName()
	}
	return filepath.Join(base, DisplayName())
}

// DefaultConfigPath returns the default config.toml path.
func DefaultConfigPath() string {
	return filepath.Join(DefaultDataDir(), "config.toml")
}

// Defaults returns a Config populated with all documented default values.
func Defaults() Config {
	dataDir := DefaultDataDir()
	return Config{
		DataDir:            dataDir,
		DBPath:             filepath.Join(dataDir, appName+".db"),
		ScraperPath:        `C:\Tools\gmaps\google-maps-scraper.exe`,
		ScraperDepth:       3,
		ScraperConcurrency: 2,
		Timezone:           "Asia/Kolkata",
		ProtectedDomains:   []string{},
		SMTPPort:           587,
		SMTPSecurity:       "starttls",
		IMAPPort:           993,
		IMAPMailbox:        "INBOX",
		DailyCap:           20,
		PerDomainCap:       1,
		DryRun:             true,
		SendWindowStart:    "09:30",
		SendWindowEnd:      "18:30",
		WeekdaysOnly:       true,
		MinGapSeconds:      60,
	}
}

// Load reads config.toml from path, applies environment overrides, clamps caps,
// writes any warnings to warnOut (if non-nil), and validates general settings.
func Load(path string, warnOut io.Writer) (*Config, []string, error) {
	if path == "" {
		path = DefaultConfigPath()
	}
	cfg := Defaults()

	md, err := toml.DecodeFile(path, &cfg)
	if err != nil {
		return nil, nil, err
	}

	if md.IsDefined("smtp_password") || md.IsDefined("imap_password") {
		return nil, nil, &RefusedError{
			Reason: fmt.Sprintf("passwords do not go in config.toml; use the environment variables printed by %s init", appName),
		}
	}

	// Ensure dry_run defaults to true when absent.
	if !md.IsDefined("dry_run") {
		cfg.DryRun = true
	}
	if !md.IsDefined("weekdays_only") {
		cfg.WeekdaysOnly = true
	}

	// Environment overrides (only the four documented variables).
	if v := strings.TrimSpace(os.Getenv(EnvDataDir())); v != "" {
		cfg.DataDir = v
		if !md.IsDefined("db_path") {
			cfg.DBPath = filepath.Join(cfg.DataDir, appName+".db")
		}
	}
	if v := strings.TrimSpace(os.Getenv(EnvScraperPath())); v != "" {
		cfg.ScraperPath = v
	}

	if cfg.DataDir == "" {
		cfg.DataDir = DefaultDataDir()
	}
	if cfg.DBPath == "" {
		cfg.DBPath = filepath.Join(cfg.DataDir, appName+".db")
	}
	if cfg.ProbeFrom == "" {
		cfg.ProbeFrom = cfg.FromAddress
	}
	if cfg.ProtectedDomains == nil {
		cfg.ProtectedDomains = []string{}
	}

	var warnings []string
	if cfg.DailyCap > 50 {
		cfg.DailyCap = 50
		w := "warning: daily_cap clamped to 50"
		warnings = append(warnings, w)
		if warnOut != nil {
			fmt.Fprintln(warnOut, w)
		}
	}
	if cfg.PerDomainCap > 2 {
		cfg.PerDomainCap = 2
		w := "warning: per_domain_cap clamped to 2"
		warnings = append(warnings, w)
		if warnOut != nil {
			fmt.Fprintln(warnOut, w)
		}
	}

	if err := cfg.Validate(); err != nil {
		return nil, warnings, err
	}
	return &cfg, warnings, nil
}

// Validate checks general configuration invariants that apply to all commands.
func (c *Config) Validate() error {
	if c.ScraperDepth < 1 || c.ScraperDepth > 10 {
		return fmt.Errorf("scraper_depth must be between 1 and 10, got %d", c.ScraperDepth)
	}
	if c.ScraperConcurrency < 1 || c.ScraperConcurrency > 4 {
		return fmt.Errorf("scraper_concurrency must be between 1 and 4, got %d", c.ScraperConcurrency)
	}
	if _, err := time.LoadLocation(c.Timezone); err != nil {
		return fmt.Errorf("invalid timezone %q: %w", c.Timezone, err)
	}
	switch strings.ToLower(c.SMTPSecurity) {
	case "starttls", "tls", "none":
	default:
		return fmt.Errorf("smtp_security must be starttls, tls, or none, got %q", c.SMTPSecurity)
	}
	if c.DailyCap < 1 {
		return fmt.Errorf("daily_cap must be positive, got %d", c.DailyCap)
	}
	if c.PerDomainCap < 1 {
		return fmt.Errorf("per_domain_cap must be positive, got %d", c.PerDomainCap)
	}
	if _, err := time.Parse("15:04", c.SendWindowStart); err != nil {
		return fmt.Errorf("invalid send_window_start %q: %w", c.SendWindowStart, err)
	}
	if _, err := time.Parse("15:04", c.SendWindowEnd); err != nil {
		return fmt.Errorf("invalid send_window_end %q: %w", c.SendWindowEnd, err)
	}
	if c.MinGapSeconds < 0 {
		return fmt.Errorf("min_gap_seconds must be non-negative, got %d", c.MinGapSeconds)
	}
	return nil
}

// Location returns the configured time.Location.
func (c *Config) Location() *time.Location {
	loc, err := time.LoadLocation(c.Timezone)
	if err != nil {
		return time.UTC
	}
	return loc
}

// SMTPPassword reads the SMTP password from the environment.
func (c *Config) SMTPPassword() string {
	return os.Getenv(EnvSMTPPassword())
}

// IMAPPassword reads the IMAP password from the environment.
func (c *Config) IMAPPassword() string {
	return os.Getenv(EnvIMAPPassword())
}

// TemplatePath returns the path to the first-touch template inside DataDir.
func (c *Config) TemplatePath() string {
	return filepath.Join(c.DataDir, "templates", "first-touch.txt")
}

// RunsDir returns the directory for scraper runs inside DataDir.
func (c *Config) RunsDir() string {
	return filepath.Join(c.DataDir, "runs")
}

// WriteTOML writes the config to path, refusing to overwrite an existing file.
func WriteTOML(path string, cfg Config) error {
	if _, err := os.Stat(path); err == nil {
		return &RefusedError{Reason: fmt.Sprintf("config already exists at %s", path)}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "# %s config. Written by `%s init`.\n", DisplayName(), appName)
	enc := toml.NewEncoder(&buf)
	if err := enc.Encode(cfg); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o600)
}
