package cli

import (
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/spf13/cobra"

	"github.com/vishalpatil20/reachwell/internal/review"
)

func newReviewCmd(flags *rootFlags) *cobra.Command {
	var listOnly bool

	cmd := &cobra.Command{
		Use:   "review",
		Short: "Review drafted emails one by one and approve, edit, or skip",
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
						out = append(out, map[string]any{
							"prospect_id": it.Prospect.ID,
							"business":    it.Business.Name,
							"draft_state": it.Draft.State,
							"revision":    it.Draft.Revision,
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
					fmt.Printf("%-4d %-28s %-10s %s\n",
						it.Prospect.ID, it.Business.Name, it.Draft.State, it.Contact.Email)
				}
				fmt.Printf("review: queued %d\n", len(items))
				return nil
			}

			// Interactive review requires a terminal (character device).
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

			model := review.NewModel(st, cfg.DataDir, cfg.UnsubscribeAddress, items)
			prog := tea.NewProgram(model)
			finalModel, err := prog.Run()
			if err != nil {
				return err
			}
			res := finalModel.(review.Model).Result()
			fmt.Printf("review: approved %d, skipped %d, edited %d\n", res.Approved, res.Skipped, res.Edited)
			return nil
		},
	}

	cmd.Flags().BoolVar(&listOnly, "list", false, "print the queue as text instead of opening the screen")
	return cmd
}
