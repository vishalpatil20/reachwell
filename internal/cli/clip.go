package cli

import (
	"context"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/vishalpatil20/reachwell/internal/clip"
	"github.com/vishalpatil20/reachwell/internal/config"
	"github.com/vishalpatil20/reachwell/internal/store"
)

func newClipCmd(flags *rootFlags) *cobra.Command {
	var (
		prospectID int64
		checkOnly  bool
	)

	cmd := &cobra.Command{
		Use:   "clip",
		Short: "Render a 25-second vertical MP4, looping GIF preview, and poster PNG from evidence screenshots",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if prospectID <= 0 {
				return newUsageError("--prospect is required")
			}

			cfg, st, err := loadConfigAndStore(flags)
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
			ev, err := st.GetEvidenceByProspect(prospectID)
			if err != nil {
				return err
			}

			if checkOnly {
				res := clip.Check(context.Background(), prospectID, ev, cfg.FFmpegPath, cfg.ClipFontPath, cfg.ClipOutDir)
				if flags.jsonOutput {
					if err := printJSON(res); err != nil {
						return err
					}
				} else {
					fmt.Printf("clip --check: prospect %d\n", prospectID)
					for _, r := range res.Rows {
						if r.Detail != "" {
							fmt.Printf("  %-12s %-52s %-12s %s\n", r.Label, r.Target, r.Status, r.Detail)
						} else {
							fmt.Printf("  %-12s %-52s %s\n", r.Label, r.Target, r.Status)
						}
					}
					if len(res.Missing) == 0 {
						fmt.Println("  missing: nothing")
					} else {
						fmt.Printf("  missing: %s\n", strings.Join(res.Missing, ", "))
					}
				}
				if len(res.Missing) > 0 {
					return newRefusedError("clip --check missing: %s", strings.Join(res.Missing, ", "))
				}
				return nil
			}

			plan, res, err := renderClipFor(cfg, st, pw, ev)
			if err != nil {
				return err
			}

			summary := clipSummary(res, prospectID)

			if flags.jsonOutput {
				return printJSON(map[string]any{
					"prospect_id": prospectID,
					"mp4_path":    res.MP4Path,
					"gif_path":    res.GIFPath,
					"poster_path": res.PosterPath,
					"mp4_url":     plan.MP4URL,
					"gif_url":     plan.GIFURL,
					"poster_url":  plan.PosterURL,
					"mp4_bytes":   res.MP4Bytes,
					"gif_bytes":   res.GIFBytes,
					"duration_ms": res.DurationMS,
				})
			}

			fmt.Printf("clip: %s\n", summary)
			if plan.MP4URL != "" {
				fmt.Printf("clip: urls %s %s %s\n", plan.MP4URL, plan.GIFURL, plan.PosterURL)
			}
			fmt.Printf("clip: files %s %s %s\n", res.MP4Path, res.GIFPath, res.PosterPath)
			return nil
		},
	}

	cmd.Flags().Int64Var(&prospectID, "prospect", 0, "prospect ID (required)")
	cmd.Flags().BoolVar(&checkOnly, "check", false, "verify ffmpeg, font, screenshots and output dir without rendering")
	return cmd
}

// renderClipFor builds the plan, renders the three files, and records the
// attempt in the clips table. `reachwell clip` and `reachwell capture` both go
// through it, so the two commands cannot drift apart in what they render or
// what they write down.
func renderClipFor(cfg *config.Config, st *store.Store, pw *store.ProspectWithBusiness, ev *store.Evidence) (*clip.Plan, *clip.RenderResult, error) {
	prospectID := pw.Prospect.ID

	fromName := ""
	if p := cfg.Active(); p != nil {
		fromName = p.FromName
	}

	plan, err := clip.BuildPlan(clip.PlanInput{
		ProspectID:    prospectID,
		Business:      pw.Business,
		Evidence:      ev,
		FromName:      fromName,
		AgencyName:    cfg.AgencyName(),
		AgencyContact: cfg.AgencyContact(),
		OutDir:        cfg.ClipOutDir,
		PublicBaseURL: cfg.ClipPublicBaseURL,
	})
	if err != nil {
		if ev != nil {
			_, _ = st.InsertClip(store.Clip{
				ProspectID: prospectID,
				EvidenceID: ev.ID,
				State:      "refused",
				Error:      err.Error(),
			})
		}
		return nil, nil, err
	}

	runID, _ := st.StartRun("clip", fmt.Sprintf("--prospect %d", prospectID))
	res, err := clip.Render(context.Background(), clip.RenderInput{
		Plan:       plan,
		FFmpegPath: cfg.FFmpegPath,
		FontPath:   cfg.ClipFontPath,
		OutDir:     cfg.ClipOutDir,
	})
	if err != nil {
		_, _ = st.InsertClip(store.Clip{
			ProspectID: prospectID,
			EvidenceID: ev.ID,
			MP4Path:    plan.MP4Path,
			State:      "failed",
			Error:      err.Error(),
		})
		_ = st.FinishRun(runID, "failed: "+err.Error())
		return plan, nil, err
	}

	if _, err := st.InsertClip(store.Clip{
		ProspectID:    prospectID,
		EvidenceID:    ev.ID,
		MP4Path:       res.MP4Path,
		GIFPath:       res.GIFPath,
		PosterPath:    res.PosterPath,
		MP4URL:        plan.MP4URL,
		GIFURL:        plan.GIFURL,
		PosterURL:     plan.PosterURL,
		GIFBytes:      res.GIFBytes,
		State:         "rendered",
		DurationMS:    res.DurationMS,
		Width:         res.Width,
		Height:        res.Height,
		FFmpegVersion: res.FFmpegVersion,
		RenderedAt:    st.Now(),
	}); err != nil {
		return plan, nil, err
	}

	_ = st.FinishRun(runID, clipSummary(res, prospectID))
	return plan, res, nil
}

// clipSummary is the one-line description of a finished render.
func clipSummary(res *clip.RenderResult, prospectID int64) string {
	return fmt.Sprintf("prospect %d, mp4 %.1fs %dx%d %.1f MB, gif 5.0s %dx%d %d KB, poster %dx%d",
		prospectID, float64(res.DurationMS)/1000.0, res.Width, res.Height, float64(res.MP4Bytes)/(1024*1024),
		res.GIFWidth, res.GIFHeight, (res.GIFBytes+1023)/1024, res.Width, res.Height)
}
