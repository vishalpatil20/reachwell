package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/vishalpatil20/reachwell/internal/scraper"
	"github.com/vishalpatil20/reachwell/internal/store"
)

func newFindCmd(flags *rootFlags) *cobra.Command {
	var (
		category     string
		area         string
		limit        int
		printCommand bool
	)

	cmd := &cobra.Command{
		Use:   "find",
		Short: "Scrape local businesses for a category and an area",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			category = strings.TrimSpace(category)
			area = strings.TrimSpace(area)
			if category == "" || area == "" {
				return newUsageError("--category and --area are required")
			}
			if limit < 1 || limit > 200 {
				return newUsageError("--limit must be between 1 and 200")
			}

			cfg, st, err := loadConfigAndStore(flags)
			if err != nil {
				return err
			}
			defer st.Close()

			if strings.TrimSpace(cfg.ScraperPath) == "" {
				return newRefusedError("scraper_path is not configured")
			}

			runLabel := "preview"
			var runID int64
			if !printCommand {
				runID, err = st.StartRun("find", fmt.Sprintf("--category %q --area %q --limit %d", category, area, limit))
				if err != nil {
					return err
				}
				runLabel = fmt.Sprintf("%d", runID)
			}

			runDir := filepath.Join(cfg.RunsDir(), runLabel)
			queriesPath := filepath.Join(runDir, "queries.txt")
			resultsPath := filepath.Join(runDir, "results.jsonl")

			rc := scraper.RunConfig{
				BinaryPath:  cfg.ScraperPath,
				RunDir:      runDir,
				QueriesPath: queriesPath,
				ResultsPath: resultsPath,
				Depth:       cfg.ScraperDepth,
				Concurrency: cfg.ScraperConcurrency,
			}

			if printCommand {
				argv := scraper.BuildArgs(rc)
				if flags.jsonOutput {
					return printJSON(map[string]any{"argv": argv})
				}
				for _, a := range argv {
					fmt.Println(a)
				}
				return nil
			}

			if err := os.MkdirAll(runDir, 0o755); err != nil {
				return err
			}
			queryLine := fmt.Sprintf("%s in %s\n", category, area)
			if err := os.WriteFile(queriesPath, []byte(queryLine), 0o644); err != nil {
				return err
			}

			if err := scraper.Run(context.Background(), rc, os.Stderr); err != nil {
				_ = st.FinishRun(runID, "error: "+err.Error())
				return err
			}

			f, err := os.Open(resultsPath)
			if err != nil {
				_ = st.FinishRun(runID, "error: "+err.Error())
				return err
			}
			defer f.Close()

			entries, badLines, err := scraper.ParseJSONL(f)
			if err != nil {
				_ = st.FinishRun(runID, "error: "+err.Error())
				return err
			}

			totalBusinesses := 0
			newBusinesses := 0
			prospectsCreated := 0
			noWebsite := 0

			for _, e := range entries {
				totalBusinesses++
				if e.Website == "" {
					noWebsite++
				}
				canCreateProspect := prospectsCreated < limit
				up, err := st.UpsertBusinessAndProspect(store.Business{
					PlaceID:     e.PlaceID,
					DataID:      e.DataID,
					CID:         e.CID,
					Name:        e.Name,
					Category:    firstNonEmpty(e.Category, category),
					Area:        area,
					Address:     e.Address,
					Phone:       e.Phone,
					Website:     e.Website,
					WebsiteHost: e.WebsiteHost,
					Rating:      e.Rating,
					ReviewCount: e.ReviewCount,
					Latitude:    e.Latitude,
					Longitude:   e.Longitude,
					RunID:       &runID,
				}, canCreateProspect)
				if err != nil {
					return err
				}
				if up.BusinessCreated {
					newBusinesses++
				}
				if up.ProspectCreated {
					prospectsCreated++
				}
			}

			summary := fmt.Sprintf("businesses %d, new %d, prospects %d, no_website %d, bad_lines %d",
				totalBusinesses, newBusinesses, prospectsCreated, noWebsite, badLines)
			_ = st.FinishRun(runID, summary)

			if flags.jsonOutput {
				return printJSON(map[string]any{
					"businesses": totalBusinesses,
					"new":        newBusinesses,
					"prospects":  prospectsCreated,
					"no_website": noWebsite,
					"bad_lines":  badLines,
				})
			}
			fmt.Printf("find: %s\n", summary)
			return nil
		},
	}

	cmd.Flags().StringVar(&category, "category", "", "business category (required)")
	cmd.Flags().StringVar(&area, "area", "", "target area (required)")
	cmd.Flags().IntVar(&limit, "limit", 40, "maximum prospects to create (max 200)")
	cmd.Flags().BoolVar(&printCommand, "print-command", false, "print the scraper argv and exit")
	return cmd
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}
