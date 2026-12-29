package cli

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/vishalpatil20/reachwell/internal/config"
	"github.com/vishalpatil20/reachwell/internal/store"
	"github.com/vishalpatil20/reachwell/internal/write"
)

func newInitCmd(flags *rootFlags) *cobra.Command {
	return &cobra.Command{
		Use:   "init",
		Short: "Create config with three profiles and database, interactive, run once",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfgPath := flags.configPath
			if _, err := os.Stat(cfgPath); err == nil {
				return newRefusedError("config already exists at %s", cfgPath)
			}

			cfg := config.Defaults()
			cfg.DataDir = filepath.Dir(cfgPath)
			cfg.DBPath = filepath.Join(cfg.DataDir, config.AppName()+".db")
			cfg.ScreenshotDir = filepath.Join(cfg.DataDir, "screenshots")
			cfg.ClipOutDir = filepath.Join(cfg.DataDir, "clips")

			reader := bufio.NewReader(os.Stdin)
			prompt := func(label, def string) string {
				if def != "" {
					fmt.Fprintf(os.Stderr, "%s [%s]: ", label, def)
				} else {
					fmt.Fprintf(os.Stderr, "%s: ", label)
				}
				line, _ := reader.ReadString('\n')
				line = strings.TrimSpace(line)
				if line == "" {
					return def
				}
				return line
			}

			fromName := prompt("Your display name", "Vishal Patil")
			dedicatedFrom := prompt("Dedicated profile from_address", "vishal@mail.openreach.agency")
			agencyFrom := prompt("Agency profile from_address (and Reply-To)", "vishal@openreach.agency")
			personalFrom := prompt("Personal profile from_address", "vishal@example.com")
			unsub := prompt("Unsubscribe address", "unsubscribe@"+firstNonEmpty(config.EmailDomain(dedicatedFrom), "example.com"))
			smtpHost := prompt("SMTP host", "smtp.example.com")
			imapHost := prompt("IMAP host", "imap.example.com")
			scraperPath := prompt("Scraper binary path", cfg.ScraperPath)
			clipBaseURL := prompt("Clip public base URL (optional)", "")
			tz := prompt("Timezone", cfg.Timezone)

			cfg.UnsubscribeAddress = unsub
			cfg.ScraperPath = scraperPath
			cfg.ClipPublicBaseURL = clipBaseURL
			cfg.Timezone = tz
			cfg.ActiveProfile = "dedicated"

			cfg.Profiles = []config.Profile{
				{
					Name:         "dedicated",
					FromAddress:  dedicatedFrom,
					FromName:     fromName,
					ReplyTo:      agencyFrom,
					SMTPHost:     smtpHost,
					SMTPPort:     587,
					SMTPSecurity: "starttls",
					SMTPUsername: dedicatedFrom,
					IMAPHost:     imapHost,
					IMAPPort:     993,
					IMAPMailbox:  "INBOX",
					DailyCap:     20,
					PerDomainCap: 1,
				},
				{
					Name:         "agency",
					FromAddress:  agencyFrom,
					FromName:     fromName,
					ReplyTo:      agencyFrom,
					SMTPHost:     smtpHost,
					SMTPPort:     587,
					SMTPSecurity: "starttls",
					SMTPUsername: agencyFrom,
					IMAPHost:     imapHost,
					IMAPPort:     993,
					IMAPMailbox:  "INBOX",
					DailyCap:     5,
					PerDomainCap: 1,
				},
				{
					Name:         "personal",
					FromAddress:  personalFrom,
					FromName:     fromName,
					ReplyTo:      personalFrom,
					SMTPHost:     smtpHost,
					SMTPPort:     587,
					SMTPSecurity: "starttls",
					SMTPUsername: personalFrom,
					IMAPHost:     imapHost,
					IMAPPort:     993,
					IMAPMailbox:  "INBOX",
					DailyCap:     5,
					PerDomainCap: 1,
				},
			}

			if err := config.WriteTOML(cfgPath, cfg); err != nil {
				return err
			}

			_ = os.MkdirAll(cfg.ScreenshotDir, 0o755)
			_ = os.MkdirAll(cfg.ClipOutDir, 0o755)

			st, err := store.Open(cfg.DBPath, cfg.Location())
			if err != nil {
				return err
			}
			_ = st.Close()

			tmplPath := cfg.TemplatePath()
			if err := write.WriteDefaultTemplate(tmplPath); err != nil {
				return err
			}

			printMissingEnvHints(&cfg)

			if flags.jsonOutput {
				return printJSON(map[string]any{
					"config":   cfgPath,
					"db":       cfg.DBPath,
					"template": tmplPath,
					"profiles": len(cfg.Profiles),
				})
			}
			fmt.Printf("init: config %s, db %s, profiles %d\n", cfgPath, cfg.DBPath, len(cfg.Profiles))
			return nil
		},
	}
}

func printMissingEnvHints(cfg *config.Config) {
	var missing []string
	for _, p := range cfg.Profiles {
		if p.SMTPPassword() == "" {
			missing = append(missing, config.EnvSMTPPassword(p.Name)+"=")
		}
		if p.IMAPPassword() == "" {
			missing = append(missing, config.EnvIMAPPassword(p.Name)+"=")
		}
	}
	if len(missing) == 0 {
		return
	}
	envPath := filepath.Join(cfg.DataDir, "env")
	fmt.Fprintf(os.Stderr, "\nMissing password environment variables. Add them to %s (chmod 600):\n", envPath)
	for _, m := range missing {
		fmt.Fprintln(os.Stderr, "  "+m)
	}
	fmt.Fprintf(os.Stderr, "Then source in ~/.bashrc or ~/.zshrc:\n  set -a; . %s; set +a\n", envPath)
}
