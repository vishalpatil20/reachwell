package cli

import (
	"context"
	"fmt"
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/spf13/cobra"

	"github.com/vishalpatil20/reachwell/internal/review"
	"github.com/vishalpatil20/reachwell/internal/store"
)

func newReviewCmd(flags *rootFlags) *cobra.Command {
	var listOnly bool

	cmd := &cobra.Command{
		Use:   "review",
		Short: "Review drafted emails one by one and approve, edit, regenerate, or skip",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, st, err := loadConfigAndStore(flags)
			if err != nil {
				return err
			}
			defer st.Close()

			if listOnly {
				items, err := st.ListReviewSummary()
				if err != nil {
					return err
				}
				if flags.jsonOutput {
					var out []map[string]any
					for _, it := range items {
						hasClip := it.Clip != nil && it.Clip.State == "rendered"
						out = append(out, map[string]any{
							"prospect_id": it.Prospect.ID,
							"business":    it.Business.Name,
							"draft_state": it.Draft.State,
							"revision":    it.Draft.Revision,
							"words":       it.Draft.Words,
							"clip":        hasClip,
							"email":       it.Contact.Email,
						})
					}
					return printJSON(map[string]any{
						"count": len(out),
						"items": out,
					})
				}
				if len(items) == 0 {
					fmt.Println("review: nothing to review")
					return nil
				}
				for _, it := range items {
					clipStr := "no"
					if it.Clip != nil && it.Clip.State == "rendered" {
						clipStr = "yes"
					}
					fmt.Printf("%-4d %-26s %-10s %-30s %dw  clip %s\n",
						it.Prospect.ID, it.Business.Name, it.Draft.State, it.Contact.Email, it.Draft.Words, clipStr)
				}
				fmt.Printf("review: queued %d\n", len(items))
				return nil
			}

			fi, err := os.Stdout.Stat()
			if err != nil || (fi.Mode()&os.ModeCharDevice) == 0 {
				return newRefusedError("review needs an interactive terminal, use review --list")
			}

			items, err := st.ListReviewQueue()
			if err != nil {
				return err
			}
			if len(items) == 0 {
				fmt.Println("review: nothing to review")
				return nil
			}

			regen := func(it store.ReviewItem) (*store.Draft, error) {
				d, _, err := writeOne(context.Background(), cfg, st, strings.ToLower(cfg.WriterMode), nil, nil, it.Prospect.ID)
				return d, err
			}

			model := review.NewModel(st, cfg, items, regen)
			prog := tea.NewProgram(model)
			finalModel, err := prog.Run()
			if err != nil {
				return err
			}
			res := finalModel.(review.Model).Result()
			fmt.Printf("review: approved %d, skipped %d, edited %d, regenerated %d\n",
				res.Approved, res.Skipped, res.Edited, res.Regenerated)
			return nil
		},
	}

	cmd.Flags().BoolVar(&listOnly, "list", false, "print the queue as text instead of opening the screen")
	return cmd
}
