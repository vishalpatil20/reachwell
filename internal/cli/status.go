package cli

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"
)

func newStatusCmd(flags *rootFlags) *cobra.Command {
	var profileName string

	cmd := &cobra.Command{
		Use:   "status",
		Short: "Counts per stage, today's sends, remaining caps, drafts and clips",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, st, err := loadConfigAndStore(flags)
			if err != nil {
				return err
			}
			defer st.Close()

			prof, err := cfg.ProfileByName(profileName)
			if err != nil {
				return err
			}

			counts, err := st.CountProspectsByState()
			if err != nil {
				return err
			}
			draftsByG, err := st.CountDraftsByGrounding()
			if err != nil {
				return err
			}
			clipsByS, err := st.CountClipsByState()
			if err != nil {
				return err
			}
			totalClips := 0
			for _, n := range clipsByS {
				totalClips += n
			}

			today := st.FormatDate(time.Now())
			sentToday, err := st.CountSendsOnDateForProfile(prof.Name, today)
			if err != nil {
				return err
			}
			schemaVer, err := st.SchemaVersion()
			if err != nil {
				return err
			}

			if flags.jsonOutput {
				return printJSON(map[string]any{
					"prospects":      counts,
					"profile":        prof.Name,
					"today_sent":     sentToday,
					"daily_cap":      prof.DailyCap,
					"per_domain_cap": prof.PerDomainCap,
					"drafts":         draftsByG,
					"clips":          clipsByS,
					"dry_run":        cfg.DryRun,
					"db_path":        cfg.DBPath,
					"schema":         schemaVer,
				})
			}

			fmt.Printf("status: prospects new %d, enriched %d, verified %d, drafted %d, approved %d, sent %d, replied %d\n",
				counts["new"], counts["enriched"], counts["verified"], counts["drafted"],
				counts["approved"], counts["sent"], counts["replied"])
			fmt.Printf("status: today sent %d of %d, dry_run %t\n", sentToday, prof.DailyCap, cfg.DryRun)
			fmt.Printf("status: drafts pass %d, fail %d, clips %d, db %s schema %d\n",
				draftsByG["pass"], draftsByG["fail"], totalClips, cfg.DBPath, schemaVer)
			fmt.Printf("status: profile %s, today sent %d of %d\n", prof.Name, sentToday, prof.DailyCap)
			return nil
		},
	}

	cmd.Flags().StringVar(&profileName, "profile", "", "report one profile's caps instead of the active one")
	return cmd
}
