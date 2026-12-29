package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

func newSuppressCmd(flags *rootFlags) *cobra.Command {
	var (
		email  string
		reason string
		note   string
	)

	cmd := &cobra.Command{
		Use:   "suppress",
		Short: "Add an email address or domain to the suppression list",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			email = strings.ToLower(strings.TrimSpace(email))
			if email == "" {
				return newUsageError("--email is required")
			}

			_, st, err := loadConfigAndStore(flags)
			if err != nil {
				return err
			}
			defer st.Close()

			added, err := st.AddSuppression(email, reason, note)
			if err != nil {
				return err
			}

			addedInt := 0
			if added {
				addedInt = 1
			}
			if flags.jsonOutput {
				return printJSON(map[string]any{
					"email":  email,
					"reason": reason,
					"added":  added,
				})
			}
			fmt.Printf("suppress: email %s, added %d\n", email, addedInt)
			return nil
		},
	}

	cmd.Flags().StringVar(&email, "email", "", "email address or domain to suppress (required)")
	cmd.Flags().StringVar(&reason, "reason", "manual", "reason for suppression")
	cmd.Flags().StringVar(&note, "note", "", "optional note")
	return cmd
}
