package cli

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/spf13/cobra"
	"github.com/wneessen/go-mail"

	"github.com/vishalpatil20/reachwell/internal/config"
	"github.com/vishalpatil20/reachwell/internal/store"
	"github.com/vishalpatil20/reachwell/internal/write"
)

type doctorCheck struct {
	Name   string `json:"name"`
	Status string `json:"status"` // ok, warn, fail
	Detail string `json:"detail"`
}

func newDoctorCmd(flags *rootFlags) *cobra.Command {
	var profileName string

	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Check config, DB, scraper, ffmpeg, font, model, DNS, SMTP and IMAP",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			var checks []doctorCheck
			add := func(name, status, detail string) {
				checks = append(checks, doctorCheck{Name: name, Status: status, Detail: detail})
			}

			cfg, warnings, err := config.Load(flags.configPath, nil)
			if err != nil {
				add("config", "fail", err.Error())
				return emitDoctor(flags, checks)
			}
			add("config", "ok", flags.configPath)

			// Database check
			st, err := store.Open(cfg.DBPath, cfg.Location())
			if err != nil {
				add("database", "fail", err.Error())
			} else {
				ver, verr := st.SchemaVersion()
				_ = st.Close()
				if verr != nil {
					add("database", "fail", verr.Error())
				} else {
					add("database", "ok", fmt.Sprintf("%s (schema %d)", cfg.DBPath, ver))
				}
			}

			// Scraper binary check
			if cfg.ScraperPath == "" {
				add("scraper", "fail", "scraper_path is empty")
			} else if _, err := os.Stat(cfg.ScraperPath); err != nil {
				add("scraper", "fail", fmt.Sprintf("not found at %s", cfg.ScraperPath))
			} else {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				c := exec.CommandContext(ctx, cfg.ScraperPath, "-h")
				out, runErr := c.CombinedOutput()
				cancel()
				if runErr != nil {
					add("scraper", "fail", fmt.Sprintf("-h failed: %v (%s)", runErr, strings.TrimSpace(string(out))))
				} else {
					add("scraper", "ok", cfg.ScraperPath)
				}
			}

			// ffmpeg check
			if ffBin, err := exec.LookPath(cfg.FFmpegPath); err != nil {
				add("ffmpeg", "fail", fmt.Sprintf("%s not found on PATH", cfg.FFmpegPath))
			} else {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				out, _ := exec.CommandContext(ctx, ffBin, "-version").CombinedOutput()
				cancel()
				first, _, _ := strings.Cut(string(out), "\n")
				add("ffmpeg", "ok", strings.TrimSpace(first))
			}

			// Font check
			if fi, err := os.Stat(cfg.ClipFontPath); err != nil || !fi.Mode().IsRegular() {
				add("clip_font", "fail", fmt.Sprintf("missing: %s", cfg.ClipFontPath))
			} else {
				add("clip_font", "ok", cfg.ClipFontPath)
			}

			// Directories writable
			checkDir := func(label, dir string) {
				if err := os.MkdirAll(dir, 0o755); err != nil {
					add(label, "fail", err.Error())
					return
				}
				f, err := os.CreateTemp(dir, ".rw-check-*")
				if err != nil {
					add(label, "fail", fmt.Sprintf("not writable: %v", err))
					return
				}
				name := f.Name()
				_ = f.Close()
				_ = os.Remove(name)
				add(label, "ok", dir)
			}
			checkDir("screenshot_dir", cfg.ScreenshotDir)
			checkDir("clip_out_dir", cfg.ClipOutDir)

			// LLM endpoint check
			llmClient := write.NewLLMClient(cfg.LLMBaseURL, cfg.LLMModel, cfg.LLMAPIKey(), 10)
			ctxLLM, cancelLLM := context.WithTimeout(context.Background(), 5*time.Second)
			if err := llmClient.CheckModel(ctxLLM); err != nil {
				add("llm_model", "warn", err.Error())
			} else {
				add("llm_model", "ok", fmt.Sprintf("%s at %s", cfg.LLMModel, cfg.LLMBaseURL))
			}
			cancelLLM()

			// Protected domains check
			if len(cfg.ProtectedDomains) == 0 {
				add("protected_domains", "fail", "empty")
			} else {
				add("protected_domains", "ok", strings.Join(cfg.ProtectedDomains, ", "))
			}

			// Cap clamp warnings
			if len(warnings) > 0 {
				add("caps", "warn", strings.Join(warnings, "; "))
			} else {
				add("caps", "ok", "all profile caps within hard limits")
			}

			// Profile checks
			var profiles []config.Profile
			if profileName != "" {
				p, err := cfg.ProfileByName(profileName)
				if err != nil {
					add("profile", "fail", err.Error())
					return emitDoctor(flags, checks)
				}
				profiles = []config.Profile{*p}
			} else {
				profiles = cfg.Profiles
			}

			for _, p := range profiles {
				prefix := "profile:" + p.Name
				fromDom := config.EmailDomain(p.FromAddress)
				if fromDom != "" {
					if mxs, err := net.LookupMX(fromDom); err != nil || len(mxs) == 0 {
						add(prefix+":mx", "warn", fmt.Sprintf("no MX for %s", fromDom))
					} else {
						add(prefix+":mx", "ok", fmt.Sprintf("%s (%d records)", fromDom, len(mxs)))
					}
					if hasTXTRecord(fromDom, "v=spf1") {
						add(prefix+":spf", "ok", fromDom)
					} else {
						add(prefix+":spf", "warn", fmt.Sprintf("no SPF TXT on %s", fromDom))
					}
					if hasTXTRecord("_dmarc."+fromDom, "v=dmarc1") {
						add(prefix+":dmarc", "ok", "_dmarc."+fromDom)
					} else {
						add(prefix+":dmarc", "warn", fmt.Sprintf("no DMARC TXT on _dmarc.%s", fromDom))
					}
				}

				smtpPass := p.SMTPPassword()
				imapPass := p.IMAPPassword()
				if smtpPass == "" {
					add(prefix+":smtp_env", "warn", config.EnvSMTPPassword(p.Name)+" not set")
				} else if p.SMTPHost != "" && p.SMTPUsername != "" {
					if err := checkSMTP(p, smtpPass); err != nil {
						add(prefix+":smtp", "fail", err.Error())
					} else {
						add(prefix+":smtp", "ok", fmt.Sprintf("%s:%d", p.SMTPHost, p.SMTPPort))
					}
				}
				if imapPass == "" {
					add(prefix+":imap_env", "warn", config.EnvIMAPPassword(p.Name)+" not set")
				} else if p.IMAPHost != "" && p.SMTPUsername != "" {
					if err := checkIMAP(p, imapPass); err != nil {
						add(prefix+":imap", "fail", err.Error())
					} else {
						add(prefix+":imap", "ok", fmt.Sprintf("%s:%d", p.IMAPHost, p.IMAPPort))
					}
				}
			}

			return emitDoctor(flags, checks)
		},
	}

	cmd.Flags().StringVar(&profileName, "profile", "", "check one profile's SMTP and IMAP instead of every profile")
	return cmd
}

func hasTXTRecord(host, prefix string) bool {
	txts, err := net.LookupTXT(host)
	if err != nil {
		return false
	}
	for _, t := range txts {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(t)), prefix) {
			return true
		}
	}
	return false
}

func checkSMTP(p config.Profile, password string) error {
	opts := []mail.Option{
		mail.WithPort(p.SMTPPort),
		mail.WithSMTPAuth(mail.SMTPAuthPlain),
		mail.WithUsername(p.SMTPUsername),
		mail.WithPassword(password),
		mail.WithTimeout(10 * time.Second),
	}
	switch strings.ToLower(p.SMTPSecurity) {
	case "tls":
		opts = append(opts, mail.WithSSL())
	case "none":
		opts = append(opts, mail.WithTLSPolicy(mail.NoTLS))
	default:
		opts = append(opts, mail.WithTLSPolicy(mail.TLSMandatory))
	}
	client, err := mail.NewClient(p.SMTPHost, opts...)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := client.DialWithContext(ctx); err != nil {
		return err
	}
	return client.Close()
}

func checkIMAP(p config.Profile, password string) error {
	addr := net.JoinHostPort(p.IMAPHost, fmt.Sprintf("%d", p.IMAPPort))
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	conn, err := tls.DialWithDialer(dialer, "tcp", addr, &tls.Config{ServerName: p.IMAPHost})
	if err != nil {
		return err
	}
	client := imapclient.New(conn, nil)
	defer client.Close()
	if err := client.Login(p.SMTPUsername, password).Wait(); err != nil {
		return err
	}
	_ = client.Logout().Wait()
	return nil
}

func emitDoctor(flags *rootFlags, checks []doctorCheck) error {
	okCount, warnCount, failCount := 0, 0, 0
	for _, c := range checks {
		switch c.Status {
		case "ok":
			okCount++
		case "warn":
			warnCount++
		case "fail":
			failCount++
		}
	}
	if flags.jsonOutput {
		if err := printJSON(map[string]any{
			"checks": checks,
			"ok":     okCount,
			"warn":   warnCount,
			"fail":   failCount,
		}); err != nil {
			return err
		}
	} else {
		for _, c := range checks {
			fmt.Printf("%-4s  %-24s  %s\n", c.Status, c.Name, c.Detail)
		}
		fmt.Printf("doctor: ok %d, warn %d, fail %d\n", okCount, warnCount, failCount)
	}
	if failCount > 0 {
		return newRefusedError("doctor found %d failing check(s)", failCount)
	}
	return nil
}
