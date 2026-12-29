package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

const appName = "reachwell"

var profileNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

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

func EnvScraperPath() string { return EnvPrefix() + "_SCRAPER_PATH" }
func EnvDataDir() string     { return EnvPrefix() + "_DATA_DIR" }
func EnvLLMAPIKey() string   { return EnvPrefix() + "_LLM_API_KEY" }

// ProfileEnvSuffix converts a profile name to its uppercase env var suffix.
func ProfileEnvSuffix(profileName string) string {
	up := strings.ToUpper(strings.TrimSpace(profileName))
	var b strings.Builder
	for i := 0; i < len(up); i++ {
		c := up[i]
		if (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			b.WriteByte(c)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

func EnvSMTPPassword(profileName string) string {
	return EnvPrefix() + "_SMTP_PASSWORD_" + ProfileEnvSuffix(profileName)
}

func EnvIMAPPassword(profileName string) string {
	return EnvPrefix() + "_IMAP_PASSWORD_" + ProfileEnvSuffix(profileName)
}

// RefusedError represents a policy or configuration refusal (exit code 1).
type RefusedError struct {
	Reason string
}

func (e *RefusedError) Error() string {
	return "refused: " + e.Reason
}

// Profile holds one complete sending identity.
type Profile struct {
	Name         string `toml:"name"`
	FromAddress  string `toml:"from_address"`
	FromName     string `toml:"from_name"`
	ReplyTo      string `toml:"reply_to"`
	SMTPHost     string `toml:"smtp_host"`
	SMTPPort     int    `toml:"smtp_port"`
	SMTPSecurity string `toml:"smtp_security"`
	SMTPUsername string `toml:"smtp_username"`
	IMAPHost     string `toml:"imap_host"`
	IMAPPort     int    `toml:"imap_port"`
	IMAPMailbox  string `toml:"imap_mailbox"`
	DailyCap     int    `toml:"daily_cap"`
	PerDomainCap int    `toml:"per_domain_cap"`
}

func (p Profile) SMTPPassword() string {
	return os.Getenv(EnvSMTPPassword(p.Name))
}

func (p Profile) IMAPPassword() string {
	return os.Getenv(EnvIMAPPassword(p.Name))
}

// Config holds all configuration loaded from config.toml and environment overrides.
// Passwords and API keys are never fields in Config.
type Config struct {
	DataDir            string   `toml:"data_dir"`
	DBPath             string   `toml:"db_path"`
	ScraperPath        string   `toml:"scraper_path"`
	ScraperDepth       int      `toml:"scraper_depth"`
	ScraperConcurrency int      `toml:"scraper_concurrency"`
	Timezone           string   `toml:"timezone"`

	ActiveProfile      string   `toml:"active_profile"`
	ProtectedDomains   []string `toml:"protected_domains"`
	UnsubscribeAddress string   `toml:"unsubscribe_address"`

	WriterMode        string `toml:"writer_mode"`
	LLMBaseURL        string `toml:"llm_base_url"`
	LLMModel          string `toml:"llm_model"`
	LLMAPIKeyEnv      string `toml:"llm_api_key_env"`
	LLMTimeoutSeconds int    `toml:"llm_timeout_seconds"`

	ScreenshotDir     string `toml:"screenshot_dir"`
	ClipOutDir        string `toml:"clip_out_dir"`
	ClipPublicBaseURL string `toml:"clip_public_base_url"`
	ClipFontPath      string `toml:"clip_font_path"`
	FFmpegPath        string `toml:"ffmpeg_path"`

	DryRun          bool   `toml:"dry_run"`
	SendWindowStart string `toml:"send_window_start"`
	SendWindowEnd   string `toml:"send_window_end"`
	WeekdaysOnly    bool   `toml:"weekdays_only"`
	MinGapSeconds   int    `toml:"min_gap_seconds"`

	Profiles []Profile `toml:"profile"`
}

// DefaultDataDir returns os.UserConfigDir() joined with appName.
func DefaultDataDir() string {
	if v := strings.TrimSpace(os.Getenv(EnvDataDir())); v != "" {
		return v
	}
	base, err := os.UserConfigDir()
	if err != nil || base == "" {
		return appName
	}
	return filepath.Join(base, appName)
}

// DefaultConfigPath returns the default config.toml path.
func DefaultConfigPath() string {
	return filepath.Join(DefaultDataDir(), "config.toml")
}

// DefaultFontPath returns the platform default font path for ffmpeg drawtext.
func DefaultFontPath() string {
	if runtime.GOOS == "darwin" {
		return "/System/Library/Fonts/Supplemental/Arial Bold.ttf"
	}
	return "/usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf"
}

// DefaultScraperPath returns ~/.local/bin/google-maps-scraper.
func DefaultScraperPath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".local", "bin", "google-maps-scraper")
}

// Defaults returns a Config populated with all documented default values.
func Defaults() Config {
	dataDir := DefaultDataDir()
	return Config{
		DataDir:            dataDir,
		DBPath:             filepath.Join(dataDir, appName+".db"),
		ScraperPath:        DefaultScraperPath(),
		ScraperDepth:       3,
		ScraperConcurrency: 2,
		Timezone:           "Asia/Kolkata",
		ActiveProfile:      "dedicated",
		ProtectedDomains:   []string{},
		WriterMode:         "llm",
		LLMBaseURL:         "http://127.0.0.1:11434/v1",
		LLMModel:           "qwen2.5:7b-instruct",
		LLMAPIKeyEnv:       EnvLLMAPIKey(),
		LLMTimeoutSeconds:  120,
		ScreenshotDir:      filepath.Join(dataDir, "screenshots"),
		ClipOutDir:         filepath.Join(dataDir, "clips"),
		ClipFontPath:       DefaultFontPath(),
		FFmpegPath:         "ffmpeg",
		DryRun:             true,
		SendWindowStart:    "09:30",
		SendWindowEnd:      "18:30",
		WeekdaysOnly:       true,
		MinGapSeconds:      60,
	}
}

// Load reads config.toml from path, rejects secret keys, applies environment
// overrides, clamps per-profile caps, derives protected_domains from all
// profiles (atomically rewriting config.toml if any domain was added), and validates.
func Load(path string, warnOut io.Writer) (*Config, []string, error) {
	if path == "" {
		path = DefaultConfigPath()
	}
	cfg := Defaults()

	md, err := toml.DecodeFile(path, &cfg)
	if err != nil {
		return nil, nil, err
	}

	if hasForbiddenSecretKeys(md) {
		return nil, nil, &RefusedError{
			Reason: fmt.Sprintf("passwords and keys do not go in config.toml; use the environment variables printed by %s init", appName),
		}
	}

	if !md.IsDefined("dry_run") {
		cfg.DryRun = true
	}
	if !md.IsDefined("weekdays_only") {
		cfg.WeekdaysOnly = true
	}

	// Environment overrides.
	if v := strings.TrimSpace(os.Getenv(EnvDataDir())); v != "" {
		cfg.DataDir = v
		if !md.IsDefined("db_path") {
			cfg.DBPath = filepath.Join(cfg.DataDir, appName+".db")
		}
		if !md.IsDefined("screenshot_dir") {
			cfg.ScreenshotDir = filepath.Join(cfg.DataDir, "screenshots")
		}
		if !md.IsDefined("clip_out_dir") {
			cfg.ClipOutDir = filepath.Join(cfg.DataDir, "clips")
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
	if cfg.ScreenshotDir == "" {
		cfg.ScreenshotDir = filepath.Join(cfg.DataDir, "screenshots")
	}
	if cfg.ClipOutDir == "" {
		cfg.ClipOutDir = filepath.Join(cfg.DataDir, "clips")
	}
	if cfg.ClipFontPath == "" {
		cfg.ClipFontPath = DefaultFontPath()
	}
	if cfg.FFmpegPath == "" {
		cfg.FFmpegPath = "ffmpeg"
	}
	if cfg.ProtectedDomains == nil {
		cfg.ProtectedDomains = []string{}
	}

	var warnings []string
	seenProfiles := map[string]bool{}
	for i := range cfg.Profiles {
		p := &cfg.Profiles[i]
		if !profileNameRe.MatchString(p.Name) {
			return nil, warnings, &RefusedError{
				Reason: fmt.Sprintf("profile name %q is not lowercase letters, digits and hyphens", p.Name),
			}
		}
		if seenProfiles[p.Name] {
			return nil, warnings, &RefusedError{
				Reason: fmt.Sprintf("duplicate profile name %q in config.toml", p.Name),
			}
		}
		seenProfiles[p.Name] = true

		if p.ReplyTo == "" {
			p.ReplyTo = p.FromAddress
		}
		if p.SMTPPort == 0 {
			p.SMTPPort = 587
		}
		if p.SMTPSecurity == "" {
			p.SMTPSecurity = "starttls"
		}
		if p.IMAPPort == 0 {
			p.IMAPPort = 993
		}
		if p.IMAPMailbox == "" {
			p.IMAPMailbox = "INBOX"
		}
		if p.DailyCap == 0 {
			p.DailyCap = 20
		}
		if p.PerDomainCap == 0 {
			p.PerDomainCap = 1
		}
		if p.DailyCap > 50 {
			p.DailyCap = 50
			w := fmt.Sprintf("warning: daily_cap clamped to 50 for profile %s", p.Name)
			warnings = append(warnings, w)
			if warnOut != nil {
				fmt.Fprintln(warnOut, w)
			}
		}
		if p.PerDomainCap > 2 {
			p.PerDomainCap = 2
			w := fmt.Sprintf("warning: per_domain_cap clamped to 2 for profile %s", p.Name)
			warnings = append(warnings, w)
			if warnOut != nil {
				fmt.Fprintln(warnOut, w)
			}
		}
	}

	if err := cfg.Validate(); err != nil {
		return nil, warnings, err
	}

	// Derive protected_domains from every profile's from_address and reply_to.
	addedDomains, sourceProfiles := deriveProtectedDomains(&cfg)
	if len(addedDomains) > 0 {
		if err := rewriteTOMLAtomic(path, cfg); err != nil {
			return nil, warnings, fmt.Errorf("rewrite config with derived protected_domains: %w", err)
		}
		if warnOut != nil {
			fmt.Fprintf(warnOut, "config: protected_domains now includes %s, derived from profiles %s\n",
				strings.Join(addedDomains, ", "), strings.Join(sourceProfiles, ", "))
		}
		// Re-read protected_domains from the rewritten file to guarantee disk sync.
		var check Config
		if _, err := toml.DecodeFile(path, &check); err == nil {
			cfg.ProtectedDomains = check.ProtectedDomains
		}
	}

	return &cfg, warnings, nil
}

func hasForbiddenSecretKeys(md toml.MetaData) bool {
	for _, key := range md.Keys() {
		if len(key) == 0 {
			continue
		}
		last := strings.ToLower(key[len(key)-1])
		if last == "smtp_password" || last == "imap_password" || last == "llm_api_key" {
			return true
		}
	}
	return false
}

func deriveProtectedDomains(cfg *Config) (added []string, sourceProfiles []string) {
	existing := map[string]bool{}
	for _, d := range cfg.ProtectedDomains {
		dl := strings.ToLower(strings.TrimSpace(d))
		if dl != "" {
			existing[dl] = true
		}
	}
	seenSrc := map[string]bool{}
	for _, p := range cfg.Profiles {
		for _, addr := range []string{p.FromAddress, p.ReplyTo} {
			dom := EmailDomain(addr)
			if dom == "" || existing[dom] {
				continue
			}
			existing[dom] = true
			cfg.ProtectedDomains = append(cfg.ProtectedDomains, dom)
			added = append(added, dom)
			if !seenSrc[p.Name] {
				seenSrc[p.Name] = true
				sourceProfiles = append(sourceProfiles, p.Name)
			}
		}
	}
	return added, sourceProfiles
}

// Validate checks configuration invariants that apply to all commands.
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
	switch strings.ToLower(c.WriterMode) {
	case "llm", "template":
	default:
		return fmt.Errorf("writer_mode must be llm or template, got %q", c.WriterMode)
	}
	if c.LLMTimeoutSeconds < 10 || c.LLMTimeoutSeconds > 600 {
		return fmt.Errorf("llm_timeout_seconds must be between 10 and 600, got %d", c.LLMTimeoutSeconds)
	}
	if !filepath.IsAbs(c.ClipFontPath) {
		return fmt.Errorf("clip_font_path must be an absolute path, got %q", c.ClipFontPath)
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
	if len(c.Profiles) == 0 {
		return &RefusedError{Reason: fmt.Sprintf("active_profile %q is not a profile in config.toml", c.ActiveProfile)}
	}
	if _, err := c.ProfileByName(c.ActiveProfile); err != nil {
		return &RefusedError{Reason: fmt.Sprintf("active_profile %q is not a profile in config.toml", c.ActiveProfile)}
	}
	for _, p := range c.Profiles {
		switch strings.ToLower(p.SMTPSecurity) {
		case "starttls", "tls", "none":
		default:
			return fmt.Errorf("profile %s: smtp_security must be starttls, tls, or none, got %q", p.Name, p.SMTPSecurity)
		}
		if p.DailyCap < 1 {
			return fmt.Errorf("profile %s: daily_cap must be positive, got %d", p.Name, p.DailyCap)
		}
		if p.PerDomainCap < 1 {
			return fmt.Errorf("profile %s: per_domain_cap must be positive, got %d", p.Name, p.PerDomainCap)
		}
	}
	return nil
}

// ProfileByName returns the named profile, or ActiveProfile if name is empty.
func (c *Config) ProfileByName(name string) (*Profile, error) {
	target := strings.TrimSpace(name)
	if target == "" {
		target = c.ActiveProfile
	}
	for i := range c.Profiles {
		if c.Profiles[i].Name == target {
			return &c.Profiles[i], nil
		}
	}
	return nil, &RefusedError{Reason: fmt.Sprintf("profile %q is not a profile in config.toml", target)}
}

// Active returns the active profile.
func (c *Config) Active() *Profile {
	p, err := c.ProfileByName(c.ActiveProfile)
	if err != nil && len(c.Profiles) > 0 {
		return &c.Profiles[0]
	}
	return p
}

// AgencyContact returns the reply-to or agency domain for clip end cards and LLM record.
func (c *Config) AgencyContact() string {
	if p, err := c.ProfileByName("agency"); err == nil && p != nil {
		if d := EmailDomain(p.FromAddress); d != "" {
			return d
		}
	}
	if p := c.Active(); p != nil {
		if d := EmailDomain(p.ReplyTo); d != "" {
			return d
		}
		if d := EmailDomain(p.FromAddress); d != "" {
			return d
		}
	}
	return ""
}

// AgencyName derives a clean display name from AgencyContact (or DisplayName if empty).
func (c *Config) AgencyName() string {
	contact := c.AgencyContact()
	if contact == "" {
		return DisplayName()
	}
	label, _, _ := strings.Cut(contact, ".")
	if label == "" {
		return DisplayName()
	}
	return strings.ToUpper(label[:1]) + label[1:]
}

// LLMAPIKey reads the LLM API key from the environment variable named by LLMAPIKeyEnv.
func (c *Config) LLMAPIKey() string {
	if strings.TrimSpace(c.LLMAPIKeyEnv) == "" {
		return ""
	}
	return os.Getenv(strings.TrimSpace(c.LLMAPIKeyEnv))
}

// Location returns the configured time.Location.
func (c *Config) Location() *time.Location {
	loc, err := time.LoadLocation(c.Timezone)
	if err != nil {
		return time.UTC
	}
	return loc
}

// TemplatePath returns the path to the first-touch template inside DataDir.
func (c *Config) TemplatePath() string {
	return filepath.Join(c.DataDir, "templates", "first-touch.txt")
}

// RunsDir returns the directory for scraper runs inside DataDir.
func (c *Config) RunsDir() string {
	return filepath.Join(c.DataDir, "runs")
}

// EmailDomain extracts the lowercased domain part of an email address.
func EmailDomain(addr string) string {
	addr = strings.TrimSpace(addr)
	if at := strings.LastIndexByte(addr, '@'); at >= 0 && at+1 < len(addr) {
		return strings.ToLower(addr[at+1:])
	}
	return ""
}

// WriteTOML writes a new config.toml, refusing to overwrite an existing file.
func WriteTOML(path string, cfg Config) error {
	if _, err := os.Stat(path); err == nil {
		return &RefusedError{Reason: fmt.Sprintf("config already exists at %s", path)}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	deriveProtectedDomains(&cfg)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := encodeTOML(cfg)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

func rewriteTOMLAtomic(path string, cfg Config) error {
	perm := os.FileMode(0o600)
	if fi, err := os.Stat(path); err == nil {
		perm = fi.Mode().Perm()
	}
	data, err := encodeTOML(cfg)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, perm); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func encodeTOML(cfg Config) ([]byte, error) {
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "# %s config. Written by `%s init`.\n", DisplayName(), appName)
	enc := toml.NewEncoder(&buf)
	if err := enc.Encode(cfg); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
