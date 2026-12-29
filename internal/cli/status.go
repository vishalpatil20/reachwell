package cli

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"
)

func newStatusCmd(flags *rootFlags) *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Counts per stage, today's sends, remaining daily cap",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, st, err := loadConfigAndStore(flags)
			if err != nil {
				return err
			}
			defer st.Close()

			counts, err := st.CountProspectsByState()
			if err != nil {
				return err
			}
			today := st.FormatDate(time.Now())
			sentToday, err := st.CountSendsOnDate(today)
			if err != nil {
				return err
			}
			schemaVer, err := st.SchemaVersion()
			if err != nil {
				return err
			}
			remaining := cfg.DailyCap - sentToday
			if remaining < 0 {
				remaining = 0
			}

			if flags.jsonOutput {
				return printJSON(map[string]any{
					"prospects":      counts,
					"today_sent":     sentToday,
					"daily_cap":      cfg.DailyCap,
					"per_domain_cap": cfg.PerDomainCap,
					"remaining_cap":  remaining,
					"dry_run":        cfg.DryRun,
					"db_path":        cfg.DBPath,
					"schema":         schemaVer,
				})
			}

			fmt.Printf("status: prospects new %d, enriched %d, verified %d, drafted %d, approved %d, sent %d, replied %d\n",
				counts["new"], counts["enriched"], counts["verified"], counts["drafted"],
				counts["approved"], counts["sent"], counts["replied"])
			fmt.Printf("status: today sent %d of %d, dry_run %t\n", sentToday, cfg.DailyCap, cfg.DryRun)
			fmt.Printf("status: db %s schema %d\n", cfg.DBPath, schemaVer)
			return nil
		},
	}
}
