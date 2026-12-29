package cli

import (
	"context"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/vishalpatil20/reachwell/internal/enrich"
	"github.com/vishalpatil20/reachwell/internal/store"
)

func newEnrichCmd(flags *rootFlags) *cobra.Command {
	var limit int

	cmd := &cobra.Command{
		Use:   "enrich",
		Short: "Find contact email addresses on prospect websites",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if limit < 1 || limit > 100 {
				return newUsageError("--limit must be between 1 and 100")
			}

			cfg, st, err := loadConfigAndStore(flags)
			if err != nil {
				return err
			}
			defer st.Close()

			runID, err := st.StartRun("enrich", fmt.Sprintf("--limit %d", limit))
			if err != nil {
				return err
			}

			cutoff := st.FormatTime(time.Now().Add(-7 * 24 * time.Hour))
			prospects, err := st.ListEnrichableProspects(cutoff, limit)
			if err != nil {
				return err
			}

			fetcher := enrich.NewFetcher(cfg.UnsubscribeAddress)
			sitesCount := 0
			foundSites := 0
			patternSites := 0
			failedSites := 0
			totalAddresses := 0

			ctx := context.Background()
			for _, pw := range prospects {
				sitesCount++
				res := fetcher.FetchSite(ctx, pw.Business.Website)

				if len(res.Addresses) > 0 {
					primIdx := enrich.SelectPrimaryIndex(res.Addresses, pw.Business.WebsiteHost)
					stored := 0
					for i, a := range res.Addresses {
						_, inserted, err := st.InsertContact(store.Contact{
							ProspectID: pw.Prospect.ID,
							Email:      a.Email,
							Source:     a.Source,
							PageURL:    a.PageURL,
							IsPrimary:  i == primIdx,
						})
						if err != nil {
							return err
						}
						if inserted {
							stored++
							totalAddresses++
						}
					}
					if err := st.UpdateProspectState(pw.Prospect.ID, "enriched", ""); err != nil {
						return err
					}
					foundSites++
					continue
				}

				if !res.FetchedAny {
					note := res.LastErrNote
					if note == "" {
						note = "site_unreachable"
					}
					if err := st.UpdateProspectState(pw.Prospect.ID, "enrich_failed", note); err != nil {
						return err
					}
					failedSites++
					continue
				}

				// Site fetched fine, no address found -> try patterns on website_host.
				patterns := enrich.GeneratePatterns(pw.Business.WebsiteHost)
				if len(patterns) == 0 {
					if err := st.UpdateProspectState(pw.Prospect.ID, "enrich_failed", "no_address_found"); err != nil {
						return err
					}
					failedSites++
					continue
				}

				for _, p := range patterns {
					_, inserted, err := st.InsertContact(store.Contact{
						ProspectID: pw.Prospect.ID,
						Email:      p.Email,
						Source:     "pattern",
						Pattern:    p.Pattern,
						IsPrimary:  false,
					})
					if err != nil {
						return err
					}
					if inserted {
						totalAddresses++
					}
				}
				if err := st.UpdateProspectState(pw.Prospect.ID, "enriched", ""); err != nil {
					return err
				}
				patternSites++
			}

			summary := fmt.Sprintf("sites %d, found %d, patterns %d, failed %d, addresses %d",
				sitesCount, foundSites, patternSites, failedSites, totalAddresses)
			_ = st.FinishRun(runID, summary)

			if flags.jsonOutput {
				return printJSON(map[string]any{
					"sites":     sitesCount,
					"found":     foundSites,
					"patterns":  patternSites,
					"failed":    failedSites,
					"addresses": totalAddresses,
				})
			}
			fmt.Printf("enrich: %s\n", summary)
			return nil
		},
	}

	cmd.Flags().IntVar(&limit, "limit", 25, "maximum prospects to enrich (max 100)")
	return cmd
}
