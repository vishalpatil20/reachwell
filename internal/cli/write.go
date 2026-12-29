package cli

import (
	"context"
	"fmt"
	"os"
	"strings"
	"text/template"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/vishalpatil20/reachwell/internal/config"
	"github.com/vishalpatil20/reachwell/internal/store"
	"github.com/vishalpatil20/reachwell/internal/write"
)

func newWriteCmd(flags *rootFlags) *cobra.Command {
	var (
		prospectID int64
		pending    bool
		mode       string
	)

	cmd := &cobra.Command{
		Use:   "write",
		Short: "Draft the email from evidence via local LLM or template, with grounding check",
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

			useMode := strings.ToLower(strings.TrimSpace(mode))
			if useMode == "" {
				useMode = strings.ToLower(cfg.WriterMode)
			}
			if useMode != "llm" && useMode != "template" {
				return newUsageError("--mode must be 'llm' or 'template'")
			}

			var tmpl *template.Template
			var llmClient *write.LLMClient
			if useMode == "template" {
				tmplPath := cfg.TemplatePath()
				if _, statErr := os.Stat(tmplPath); statErr != nil {
					tmplPath = ""
				}
				tmpl, err = write.LoadTemplate(tmplPath)
				if err != nil {
					return newRefusedError("%v", err)
				}
			} else {
				llmClient = write.NewLLMClient(cfg.LLMBaseURL, cfg.LLMModel, cfg.LLMAPIKey(), cfg.LLMTimeoutSeconds)
				if err := llmClient.CheckModel(context.Background()); err != nil {
					return err
				}
			}

			if prospectID > 0 {
				d, hasClip, err := writeOne(context.Background(), cfg, st, useMode, tmpl, llmClient, prospectID)
				if err != nil {
					return err
				}
				if flags.jsonOutput {
					return printJSON(d)
				}
				clipLabel := "no"
				if hasClip {
					clipLabel = "yes"
				}
				modelPart := ""
				if d.Model != "" {
					modelPart = ", model " + d.Model
				}
				fmt.Printf("write: prospect %d, mode %s%s, words %d, subject %d, grounded %s, clip %s\n",
					prospectID, d.Mode, modelPart, d.Words, utf8.RuneCountInString(d.Subject), d.Grounding, clipLabel)
				return nil
			}

			// --pending: every verified prospect with usable evidence, oldest first, at most 25.
			list, err := st.ListVerifiedProspectsWithEvidence(25)
			if err != nil {
				return err
			}
			drafted := 0
			refused := 0
			skipped := 0
			var results []map[string]any

			for _, pw := range list {
				d, _, err := writeOne(context.Background(), cfg, st, useMode, tmpl, llmClient, pw.Prospect.ID)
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
				drafted++
				if !flags.jsonOutput {
					fmt.Printf("write: prospect %d, mode %s, words %d, subject %d, grounded %s\n",
						pw.Prospect.ID, d.Mode, d.Words, utf8.RuneCountInString(d.Subject), d.Grounding)
				}
				results = append(results, map[string]any{
					"prospect_id": pw.Prospect.ID,
					"draft_id":    d.ID,
					"revision":    d.Revision,
				})
			}

			if flags.jsonOutput {
				return printJSON(map[string]any{
					"drafted": drafted,
					"refused": refused,
					"skipped": skipped,
					"items":   results,
				})
			}
			fmt.Printf("write: drafted %d, refused %d, skipped %d\n", drafted, refused, skipped)
			return nil
		},
	}

	cmd.Flags().Int64Var(&prospectID, "prospect", 0, "draft for one prospect")
	cmd.Flags().BoolVar(&pending, "pending", false, "draft every verified prospect with usable evidence (max 25)")
	cmd.Flags().StringVar(&mode, "mode", "", "llm or template (defaults to writer_mode in config)")
	return cmd
}

func writeOne(ctx context.Context, cfg *config.Config, st *store.Store, mode string, tmpl *template.Template, llmClient *write.LLMClient, prospectID int64) (*store.Draft, bool, error) {
	pw, err := st.GetProspectWithBusiness(prospectID)
	if err != nil {
		return nil, false, err
	}
	if pw == nil {
		return nil, false, newRefusedError("prospect %d not found", prospectID)
	}
	if pw.Prospect.State != "verified" && pw.Prospect.State != "drafted" {
		return nil, false, newRefusedError("prospect %d is in state %q, must be verified", prospectID, pw.Prospect.State)
	}

	existing, err := st.GetLatestDraft(prospectID)
	if err != nil {
		return nil, false, err
	}
	if existing != nil && (existing.State == "approved" || existing.State == "sent") {
		return nil, false, newRefusedError("prospect %d already has a %s draft", prospectID, existing.State)
	}

	contact, err := st.GetPrimaryContact(prospectID)
	if err != nil {
		return nil, false, err
	}
	if contact == nil || contact.Verification != "valid" {
		return nil, false, newRefusedError("prospect %d primary contact is not valid", prospectID)
	}

	ev, err := st.GetEvidenceByProspect(prospectID)
	if err != nil {
		return nil, false, err
	}
	if ev == nil {
		return nil, false, newRefusedError("prospect %d has no evidence row; run evidence set first", prospectID)
	}
	if ev.Seen {
		return nil, false, newRefusedError("prospect %d already appears in that answer; the pitch would be false", prospectID)
	}

	// Check clip URL consistency.
	cl, err := st.GetLatestClip(prospectID)
	if err != nil {
		return nil, false, err
	}
	hasClip := false
	if cl != nil && cl.State == "rendered" {
		if (cl.MP4URL == "" || cl.GIFURL == "") && strings.TrimSpace(cfg.ClipPublicBaseURL) == "" {
			return nil, false, newRefusedError("clip %d has no public URL; set clip_public_base_url and render it again", prospectID)
		}
		if cl.MP4URL != "" && cl.GIFURL != "" {
			hasClip = true
		}
	}

	fromName := ""
	if p := cfg.Active(); p != nil {
		fromName = p.FromName
	}
	rec := write.BuildRecord(pw.Business, *ev, fromName, cfg.AgencyName(), cfg.AgencyContact())

	var raw string
	modelUsed := ""
	if mode == "template" {
		if tmpl == nil {
			tmplPath := cfg.TemplatePath()
			if _, statErr := os.Stat(tmplPath); statErr != nil {
				tmplPath = ""
			}
			tmpl, err = write.LoadTemplate(tmplPath)
			if err != nil {
				return nil, false, newRefusedError("%v", err)
			}
		}
		raw, err = write.RenderTemplate(tmpl, rec)
		if err != nil {
			return nil, false, err
		}
	} else {
		if llmClient == nil {
			llmClient = write.NewLLMClient(cfg.LLMBaseURL, cfg.LLMModel, cfg.LLMAPIKey(), cfg.LLMTimeoutSeconds)
			if err := llmClient.CheckModel(ctx); err != nil {
				return nil, false, err
			}
		}
		userJSON, err := write.BuildUserJSON(rec)
		if err != nil {
			return nil, false, err
		}
		raw, err = llmClient.Complete(ctx, userJSON)
		if err != nil {
			return nil, false, err
		}
		modelUsed = cfg.LLMModel
	}

	checked, gRes, err := write.CheckAndNormalize(raw, rec, ev.Seen)
	if err != nil {
		if !gRes.OK && len(gRes.Tokens) > 0 && mode == "llm" {
			fmt.Fprintf(os.Stderr, "--- rejected model output ---\n%s\n--- end ---\n", raw)
		}
		return nil, false, err
	}

	finalBody := checked.Body
	if hasClip {
		finalBody = write.AppendClipBlock(finalBody, cl.GIFURL, cl.MP4URL)
	}

	saved, err := st.SaveNewDraft(store.Draft{
		ProspectID: prospectID,
		ContactID:  contact.ID,
		Mode:       mode,
		Model:      modelUsed,
		Grounding:  "pass",
		Words:      checked.Words,
		Subject:    checked.Subject,
		Body:       finalBody,
	})
	if err != nil {
		return nil, false, err
	}
	return saved, hasClip, nil
}
