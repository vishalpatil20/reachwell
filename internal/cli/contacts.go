package cli

import (
	"fmt"

	"github.com/spf13/cobra"
)

func newContactsCmd(flags *rootFlags) *cobra.Command {
	var prospectID int64

	cmd := &cobra.Command{
		Use:   "contacts",
		Short: "List the addresses found for a prospect",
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

			contacts, err := st.ListContactsByProspect(prospectID)
			if err != nil {
				return err
			}

			if flags.jsonOutput {
				return printJSON(map[string]any{
					"prospect_id": prospectID,
					"contacts":    contacts,
				})
			}

			for _, c := range contacts {
				prim := ""
				if c.IsPrimary {
					prim = " [primary]"
				}
				fmt.Printf("%d  %-32s  %-8s  %-10s  %s%s\n",
					c.ID, c.Email, c.Source, c.Verification, c.PageURL, prim)
			}
			fmt.Printf("contacts: prospect %d, total %d\n", prospectID, len(contacts))
			return nil
		},
	}

	cmd.Flags().Int64Var(&prospectID, "prospect", 0, "prospect ID (required)")
	return cmd
}
