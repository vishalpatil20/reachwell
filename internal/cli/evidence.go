package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/vishalpatil20/reachwell/internal/draft"
	"github.com/vishalpatil20/reachwell/internal/store"
)

func newEvidenceCmd(flags *rootFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "evidence",
		Short: "Record or show AI-visibility evidence for a prospect",
	}
	cmd.AddCommand(
		newEvidenceSetCmd(flags),
		newEvidenceShowCmd(flags),
	)
	return cmd
}

func newEvidenceSetCmd(flags *rootFlags) *cobra.Command {
	var (
		prospectID int64
		query      string
		assistants string
		seenStr    string
		rivals     string
		pageURL    string
		why        string
	)

	cmd := &cobra.Command{
		Use:   "set",
		Short: "Record the AI-visibility evidence for one prospect",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if prospectID <= 0 {
				return newUsageError("--prospect is required")
			}
			if strings.TrimSpace(query) == "" {
				return newUsageError("--query is required")
			}
			if strings.TrimSpace(assistants) == "" {
				return newUsageError("--assistants is required")
			}
			var seen bool
			switch strings.ToLower(strings.TrimSpace(seenStr)) {
			case "no":
				seen = false
			case "yes":
				seen = true
			default:
				return newUsageError("--seen must be 'no' or 'yes'")
			}

			_, st, err := loadConfigAndStore(flags)
			if err != nil {
				return err
			}
			defer st.Close()

			pw, err := st.GetProspectWithBusiness(prospectID)
			if err != nil {
				return err
			}
			if pw == nil {
				return newRefusedError("prospect %d not found", prospectID)
			}

			ev := store.Evidence{
				ProspectID: prospectID,
				Query:      strings.TrimSpace(query),
				Assistants: strings.TrimSpace(assistants),
				Seen:       seen,
				Rivals:     strings.TrimSpace(rivals),
				PageURL:    strings.TrimSpace(pageURL),
				Why:        strings.TrimSpace(why),
			}
			if err := draft.ValidateEvidence(ev, pw.Business.WebsiteHost); err != nil {
				return err
			}

			id, err := st.UpsertEvidence(ev)
			if err != nil {
				return err
			}

			if flags.jsonOutput {
				return printJSON(map[string]any{
					"id":          id,
					"prospect_id": prospectID,
					"seen":        seen,
				})
			}
			fmt.Printf("evidence: prospect %d, seen %s, saved 1\n", prospectID, strings.ToLower(strings.TrimSpace(seenStr)))
			return nil
		},
	}

	cmd.Flags().Int64Var(&prospectID, "prospect", 0, "prospect ID (required)")
	cmd.Flags().StringVar(&query, "query", "", "search query asked to assistants (required)")
	cmd.Flags().StringVar(&assistants, "assistants", "", "comma-separated assistants (required)")
	cmd.Flags().StringVar(&seenStr, "seen", "", "whether business appeared: no or yes (required)")
	cmd.Flags().StringVar(&rivals, "rivals", "", "competitors named in the answer (required when --seen no)")
	cmd.Flags().StringVar(&pageURL, "page", "", "page URL on prospect's own website (required when --seen no)")
	cmd.Flags().StringVar(&why, "why", "", "one-sentence reason in your own words (required when --seen no)")
	return cmd
}

func newEvidenceShowCmd(flags *rootFlags) *cobra.Command {
	var prospectID int64

	cmd := &cobra.Command{
		Use:   "show",
		Short: "Print stored AI-visibility evidence for one prospect",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if prospectID <= 0 {
				return newUsageError("--prospect is required")
			}

			_, st, err := loadConfigAndStore(flags)
			if err != nil {
				return err
			}
			defer st.Close()

			ev, err := st.GetEvidenceByProspect(prospectID)
			if err != nil {
				return err
			}
			if ev == nil {
				return newRefusedError("no evidence stored for prospect %d", prospectID)
			}

			displayAssistants, err := draft.FormatAssistants(ev.Assistants)
			if err != nil {
				displayAssistants = ev.Assistants
			}
			seenText := "no"
			if ev.Seen {
				seenText = "yes"
			}

			if flags.jsonOutput {
				return printJSON(map[string]any{
					"prospect_id": ev.ProspectID,
					"query":       ev.Query,
					"assistants":  ev.Assistants,
					"display":     displayAssistants,
					"seen":        ev.Seen,
					"rivals":      ev.Rivals,
					"page_url":    ev.PageURL,
					"why":         ev.Why,
					"captured_at": ev.CapturedAt,
				})
			}

			fmt.Printf("prospect:    %d\n", ev.ProspectID)
			fmt.Printf("query:       %s\n", ev.Query)
			fmt.Printf("assistants:  %s (%s)\n", displayAssistants, ev.Assistants)
			fmt.Printf("seen:        %s\n", seenText)
			fmt.Printf("rivals:      %s\n", ev.Rivals)
			fmt.Printf("page:        %s\n", ev.PageURL)
			fmt.Printf("why:         %s\n", ev.Why)
			fmt.Printf("captured_at: %s\n", ev.CapturedAt)
			fmt.Printf("evidence: prospect %d, shown 1\n", ev.ProspectID)
			return nil
		},
	}

	cmd.Flags().Int64Var(&prospectID, "prospect", 0, "prospect ID (required)")
	return cmd
}
