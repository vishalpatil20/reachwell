package cli

import (
	"fmt"
	"os"
	"text/template"

	"github.com/spf13/cobra"

	"github.com/vishalpatil20/reachwell/internal/config"
	"github.com/vishalpatil20/reachwell/internal/draft"
	"github.com/vishalpatil20/reachwell/internal/store"
)

func newDraftCmd(flags *rootFlags) *cobra.Command {
	var (
		prospectID int64
		pending    bool
	)

	cmd := &cobra.Command{
		Use:   "draft",
		Short: "Assemble the draft for one prospect or every pending verified prospect",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if (prospectID > 0 && pending) || (prospectID <= 0 && !pending) {
				return newUsageError("exactly one of --prospect or --pending is required")
			}

			cfg, st, err := loadConfigAndStore(flags)
			if err != nil {
				return err
			}
			defer st.Close()

			tmplPath := cfg.TemplatePath()
			if _, statErr := os.Stat(tmplPath); statErr != nil {
				tmplPath = ""
			}
			tmpl, err := draft.LoadTemplate(tmplPath)
			if err != nil {
				return newRefusedError("%v", err)
			}

			if prospectID > 0 {
				d, err := draftOne(cfg, st, tmpl, prospectID)
				if err != nil {
					return err
				}
				if flags.jsonOutput {
					return printJSON(d)
				}
				fmt.Printf("Subject: %s\n\n%s\n\n", d.Subject, d.Body)
				fmt.Printf("draft: prospect %d, drafted 1, rev %d\n", prospectID, d.Revision)
				return nil
			}

			// --pending: oldest verified prospects with evidence, at most 25.
			list, err := st.ListVerifiedProspectsWithEvidence(25)
			if err != nil {
				return err
			}
			created := 0
			refused := 0
			var results []map[string]any
			for _, pw := range list {
				d, err := draftOne(cfg, st, tmpl, pw.Prospect.ID)
				if err != nil {
					refused++
					if !flags.jsonOutput {
						fmt.Printf("prospect %d: %v\n", pw.Prospect.ID, err)
					}
					results = append(results, map[string]any{
						"prospect_id": pw.Prospect.ID,
						"error":       err.Error(),
					})
					continue
				}
				created++
				if !flags.jsonOutput {
					fmt.Printf("prospect %d: drafted rev %d (%s)\n", pw.Prospect.ID, d.Revision, d.Subject)
				}
				results = append(results, map[string]any{
					"prospect_id": pw.Prospect.ID,
					"draft_id":    d.ID,
					"subject":     d.Subject,
				})
			}

			if flags.jsonOutput {
				return printJSON(map[string]any{
					"drafted": created,
					"refused": refused,
					"items":   results,
				})
			}
			fmt.Printf("draft: drafted %d, refused %d\n", created, refused)
			return nil
		},
	}

	cmd.Flags().Int64Var(&prospectID, "prospect", 0, "assemble draft for one prospect")
	cmd.Flags().BoolVar(&pending, "pending", false, "assemble drafts for verified prospects with evidence (max 25)")
	return cmd
}

func draftOne(cfg *config.Config, st *store.Store, tmpl *template.Template, prospectID int64) (*store.Draft, error) {
	pw, err := st.GetProspectWithBusiness(prospectID)
	if err != nil {
		return nil, err
	}
	if pw == nil {
		return nil, newRefusedError("prospect %d not found", prospectID)
	}
	if pw.Prospect.State != "verified" {
		return nil, newRefusedError("prospect %d is in state %q, must be verified", prospectID, pw.Prospect.State)
	}

	existing, err := st.GetLatestDraft(prospectID)
	if err != nil {
		return nil, err
	}
	if existing != nil && (existing.State == "approved" || existing.State == "sent") {
		return nil, newRefusedError("prospect %d already has a %s draft", prospectID, existing.State)
	}

	contact, err := st.GetPrimaryContact(prospectID)
	if err != nil {
		return nil, err
	}
	if contact == nil || contact.Verification != "valid" {
		return nil, newRefusedError("prospect %d primary contact is not valid", prospectID)
	}

	ev, err := st.GetEvidenceByProspect(prospectID)
	if err != nil {
		return nil, err
	}
	if ev == nil {
		return nil, newRefusedError("prospect %d has no evidence row; run evidence set first", prospectID)
	}

	subject, body, err := draft.Assemble(tmpl, pw.Business, ev, cfg.FromName, cfg.UnsubscribeAddress)
	if err != nil {
		return nil, err
	}

	return st.CreateDraft(prospectID, contact.ID, subject, body)
}
