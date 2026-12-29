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
)

type doctorCheck struct {
	Name   string `json:"name"`
	Status string `json:"status"` // ok, warn, fail
	Detail string `json:"detail"`
}

func newDoctorCmd(flags *rootFlags) *cobra.Command {
	return &cobra.Command{
		Use:   "doctor",
		Short: "Check config, paths, DNS, SMTP and IMAP settings",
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

			// Daily cap clamp check
			clamped := false
			for _, w := range warnings {
				if strings.Contains(w, "daily_cap") {
					clamped = true
				}
			}
			if clamped {
				add("daily_cap", "warn", fmt.Sprintf("clamped to %d", cfg.DailyCap))
			} else {
				add("daily_cap", "ok", fmt.Sprintf("%d (<= 50)", cfg.DailyCap))
			}

			// Protected domains check
			fromDomain := domainOf(cfg.FromAddress)
			if len(cfg.ProtectedDomains) == 0 {
				add("protected_domains", "warn", "empty; add your primary domain to protect it")
			} else {
				fromProtected := false
				for _, pd := range cfg.ProtectedDomains {
					if strings.EqualFold(strings.TrimSpace(pd), fromDomain) && fromDomain != "" {
						fromProtected = true
						break
					}
				}
				if fromProtected {
					add("protected_domains", "warn", fmt.Sprintf("%s includes from_address domain %s (live sends require --allow-primary-domain or a separate outreach domain)",
						strings.Join(cfg.ProtectedDomains, ", "), fromDomain))
				} else if fromDomain != "" {
					add("protected_domains", "ok", fmt.Sprintf("%s (sending from %s)",
						strings.Join(cfg.ProtectedDomains, ", "), fromDomain))
				} else {
					add("protected_domains", "ok", strings.Join(cfg.ProtectedDomains, ", "))
				}
			}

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

			// DNS checks on from_address domain
			if fromDomain == "" {
				add("dns_mx", "warn", "from_address not set")
				add("dns_spf", "warn", "from_address not set")
				add("dns_dmarc", "warn", "from_address not set")
			} else {
				if mxs, err := net.LookupMX(fromDomain); err != nil || len(mxs) == 0 {
					add("dns_mx", "fail", fmt.Sprintf("no MX for %s", fromDomain))
				} else {
					add("dns_mx", "ok", fmt.Sprintf("%s (%d records)", fromDomain, len(mxs)))
				}
				txts, err := net.LookupTXT(fromDomain)
				hasSPF := false
				if err == nil {
					for _, t := range txts {
						if strings.HasPrefix(strings.ToLower(strings.TrimSpace(t)), "v=spf1") {
							hasSPF = true
							break
						}
					}
				}
				if hasSPF {
					add("dns_spf", "ok", fmt.Sprintf("SPF found on %s", fromDomain))
				} else {
					add("dns_spf", "warn", fmt.Sprintf("no SPF TXT record on %s", fromDomain))
				}

				dmarcTxts, err := net.LookupTXT("_dmarc." + fromDomain)
				hasDMARC := false
				if err == nil {
					for _, t := range dmarcTxts {
						if strings.HasPrefix(strings.ToLower(strings.TrimSpace(t)), "v=dmarc1") {
							hasDMARC = true
							break
						}
					}
				}
				if hasDMARC {
					add("dns_dmarc", "ok", fmt.Sprintf("DMARC found on _dmarc.%s", fromDomain))
				} else {
					add("dns_dmarc", "warn", fmt.Sprintf("no DMARC TXT record on _dmarc.%s", fromDomain))
				}
			}

			// Env password checks
			smtpPass := cfg.SMTPPassword()
			imapPass := cfg.IMAPPassword()
			if smtpPass == "" {
				add("env_smtp_password", "warn", config.EnvSMTPPassword()+" is not set")
			} else {
				add("env_smtp_password", "ok", "set")
			}
			if imapPass == "" {
				add("env_imap_password", "warn", config.EnvIMAPPassword()+" is not set")
			} else {
				add("env_imap_password", "ok", "set")
			}

			// SMTP connectivity & auth check
			if cfg.SMTPHost == "" || cfg.SMTPUsername == "" || smtpPass == "" {
				add("smtp", "warn", "not fully configured")
			} else {
				if err := checkSMTP(cfg, smtpPass); err != nil {
					add("smtp", "fail", err.Error())
				} else {
					add("smtp", "ok", fmt.Sprintf("%s:%d (%s)", cfg.SMTPHost, cfg.SMTPPort, cfg.SMTPSecurity))
				}
			}

			// IMAP connectivity check
			if cfg.IMAPHost == "" || cfg.SMTPUsername == "" || imapPass == "" {
				add("imap", "warn", "not fully configured")
			} else {
				if err := checkIMAP(cfg, imapPass); err != nil {
					add("imap", "fail", err.Error())
				} else {
					add("imap", "ok", fmt.Sprintf("%s:%d", cfg.IMAPHost, cfg.IMAPPort))
				}
			}

			if smtpPass == "" || imapPass == "" {
				if !flags.jsonOutput {
					printMissingEnvCommands()
				}
			}

			return emitDoctor(flags, checks)
		},
	}
}

func checkSMTP(cfg *config.Config, password string) error {
	opts := []mail.Option{
		mail.WithPort(cfg.SMTPPort),
		mail.WithSMTPAuth(mail.SMTPAuthPlain),
		mail.WithUsername(cfg.SMTPUsername),
		mail.WithPassword(password),
		mail.WithTimeout(10 * time.Second),
	}
	switch strings.ToLower(cfg.SMTPSecurity) {
	case "tls":
		opts = append(opts, mail.WithSSL())
	case "none":
		opts = append(opts, mail.WithTLSPolicy(mail.NoTLS))
	default:
		opts = append(opts, mail.WithTLSPolicy(mail.TLSMandatory))
	}
	client, err := mail.NewClient(cfg.SMTPHost, opts...)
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

func checkIMAP(cfg *config.Config, password string) error {
	addr := net.JoinHostPort(cfg.IMAPHost, fmt.Sprintf("%d", cfg.IMAPPort))
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	conn, err := tls.DialWithDialer(dialer, "tcp", addr, &tls.Config{ServerName: cfg.IMAPHost})
	if err != nil {
		return err
	}
	client := imapclient.New(conn, nil)
	defer client.Close()
	if err := client.Login(cfg.SMTPUsername, password).Wait(); err != nil {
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
			fmt.Printf("%-4s  %-18s  %s\n", c.Status, c.Name, c.Detail)
		}
		fmt.Printf("doctor: ok %d, warn %d, fail %d\n", okCount, warnCount, failCount)
	}
	if failCount > 0 {
		return newRefusedError("doctor found %d failing check(s)", failCount)
	}
	return nil
}
