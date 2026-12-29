package cli

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/vishalpatil20/reachwell/internal/config"
	"github.com/vishalpatil20/reachwell/internal/draft"
	"github.com/vishalpatil20/reachwell/internal/store"
)

func newInitCmd(flags *rootFlags) *cobra.Command {
	return &cobra.Command{
		Use:   "init",
		Short: "Create config and database, interactive, run once",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfgPath := flags.configPath
			if _, err := os.Stat(cfgPath); err == nil {
				return newRefusedError("config already exists at %s", cfgPath)
			}

			cfg := config.Defaults()
			cfg.DataDir = filepath.Dir(cfgPath)
			cfg.DBPath = filepath.Join(cfg.DataDir, config.AppName()+".db")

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

			cfg.FromName = prompt("From name", cfg.FromName)
			cfg.FromAddress = prompt("From address", cfg.FromAddress)
			cfg.ProbeFrom = cfg.FromAddress
			cfg.UnsubscribeAddress = prompt("Unsubscribe address", cfg.FromAddress)
			prot := prompt("Protected domains (comma separated)", domainOf(cfg.FromAddress))
			cfg.ProtectedDomains = splitCSV(prot)
			cfg.SMTPHost = prompt("SMTP host", cfg.SMTPHost)
			cfg.SMTPUsername = prompt("SMTP username", cfg.FromAddress)
			cfg.IMAPHost = prompt("IMAP host", cfg.IMAPHost)
			cfg.ScraperPath = prompt("Scraper binary path", cfg.ScraperPath)
			cfg.Timezone = prompt("Timezone", cfg.Timezone)

			if err := config.WriteTOML(cfgPath, cfg); err != nil {
				return err
			}

			st, err := store.Open(cfg.DBPath, cfg.Location())
			if err != nil {
				return err
			}
			_ = st.Close()

			tmplPath := cfg.TemplatePath()
			if err := draft.WriteDefaultTemplate(tmplPath); err != nil {
				return err
			}

			printMissingEnvCommands()

			if flags.jsonOutput {
				return printJSON(map[string]any{
					"config":   cfgPath,
					"db":       cfg.DBPath,
					"template": tmplPath,
				})
			}
			fmt.Printf("init: config %s, db %s, template %s\n", cfgPath, cfg.DBPath, tmplPath)
			return nil
		},
	}
}

func printMissingEnvCommands() {
	if os.Getenv(config.EnvSMTPPassword()) == "" {
		fmt.Fprintf(os.Stderr, "\nSet %s in PowerShell:\n", config.EnvSMTPPassword())
		fmt.Fprintln(os.Stderr, `$secure = Read-Host -AsSecureString "SMTP password"`)
		fmt.Fprintln(os.Stderr, `$plain  = [Runtime.InteropServices.Marshal]::PtrToStringAuto([Runtime.InteropServices.Marshal]::SecureStringToBSTR($secure))`)
		fmt.Fprintf(os.Stderr, "[Environment]::SetEnvironmentVariable('%s', $plain, 'User')\n", config.EnvSMTPPassword())
		fmt.Fprintln(os.Stderr, `$plain = $null`)
	}
	if os.Getenv(config.EnvIMAPPassword()) == "" {
		fmt.Fprintf(os.Stderr, "\nSet %s in PowerShell:\n", config.EnvIMAPPassword())
		fmt.Fprintln(os.Stderr, `$secure = Read-Host -AsSecureString "IMAP password"`)
		fmt.Fprintln(os.Stderr, `$plain  = [Runtime.InteropServices.Marshal]::PtrToStringAuto([Runtime.InteropServices.Marshal]::SecureStringToBSTR($secure))`)
		fmt.Fprintf(os.Stderr, "[Environment]::SetEnvironmentVariable('%s', $plain, 'User')\n", config.EnvIMAPPassword())
		fmt.Fprintln(os.Stderr, `$plain = $null`)
	}
}

func domainOf(email string) string {
	email = strings.TrimSpace(email)
	if at := strings.LastIndex(email, "@"); at >= 0 && at+1 < len(email) {
		return strings.ToLower(email[at+1:])
	}
	return ""
}

func splitCSV(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		p := strings.TrimSpace(part)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
