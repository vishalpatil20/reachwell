package cli

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/vishalpatil20/reachwell/internal/send"
	"github.com/vishalpatil20/reachwell/internal/store"
)

func newSendCmd(flags *rootFlags) *cobra.Command {
	var (
		prospectID         int64
		next               bool
		live               bool
		allowPrimaryDomain bool
	)

	cmd := &cobra.Command{
		Use:   "send",
		Short: "Send one approved message (dry run unless --live)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if (prospectID > 0 && next) || (prospectID <= 0 && !next) {
				return newUsageError("exactly one of --prospect or --next is required")
			}

			cfg, st, err := loadConfigAndStore(flags)
			if err != nil {
				return err
			}
			defer st.Close()

			if next {
				id, err := st.GetNextApprovedProspect()
				if err != nil {
					return err
				}
				if id == 0 {
					return newRefusedError("no approved prospect ready to send")
				}
				prospectID = id
			}

			pw, err := st.GetProspectWithBusiness(prospectID)
			if err != nil {
				return err
			}
			if pw == nil {
				return newRefusedError("prospect %d not found", prospectID)
			}

			contact, err := st.GetPrimaryContact(prospectID)
			if err != nil {
				return err
			}
			draftRec, err := st.GetLatestDraft(prospectID)
			if err != nil {
				return err
			}

			if strings.TrimSpace(cfg.FromAddress) == "" {
				return newRefusedError("from_address is not configured")
			}
			if strings.TrimSpace(cfg.UnsubscribeAddress) == "" {
				return newRefusedError("unsubscribe_address is not configured")
			}

			var pm *send.PreparedMessage
			if draftRec != nil && contact != nil {
				pm, err = send.PrepareMessage(cfg, pw.Business.Name, contact.Email, pw.Business.WebsiteHost, draftRec.Subject, draftRec.Body)
				if err != nil {
					return err
				}
			}

			now := time.Now().In(cfg.Location())
			out := send.CheckGuards(send.GuardInput{
				Config:             cfg,
				Store:              st,
				Now:                now,
				Prospect:           pw.Prospect,
				Business:           pw.Business,
				Contact:            contact,
				Draft:              draftRec,
				Live:               live,
				AllowPrimaryDomain: allowPrimaryDomain,
				ConfirmIn:          os.Stdin,
				ConfirmPrompt: func() {
					if pm != nil {
						printPreparedPreview(pm, false)
					}
					fmt.Fprint(os.Stderr, "Type SEND FOR REAL to send this email: ")
				},
			})

			if out.DryRun {
				if flags.jsonOutput {
					return printJSON(map[string]any{
						"mode":       "dry_run",
						"from":       pm.FromAddress,
						"to":         pm.ToAddress,
						"subject":    pm.Subject,
						"message_id": pm.MessageID,
						"body":       pm.Body,
					})
				}
				printPreparedPreview(pm, true)
				return nil
			}
			if out.Err != nil {
				return out.Err
			}

			actualMsgID, err := send.SendOne(context.Background(), cfg, pm)
			if err != nil {
				cid := contact.ID
				_ = st.InsertSendAttempt(store.SendAttempt{
					ProspectID: pw.Prospect.ID,
					ContactID:  &cid,
					At:         now.Format(time.RFC3339),
					Mode:       "live",
					Outcome:    "error",
					Detail:     err.Error(),
				})
				return err
			}

			sentAt := time.Now().In(cfg.Location())
			if _, err := st.RecordLiveSend(store.Send{
				ProspectID:      pw.Prospect.ID,
				ContactID:       contact.ID,
				DraftID:         draftRec.ID,
				MessageID:       actualMsgID,
				FromAddress:     cfg.FromAddress,
				ToAddress:       contact.Email,
				RecipientDomain: pm.RecipientDomain,
				SentOn:          sentAt.Format("2006-01-02"),
				SentAt:          sentAt.Format(time.RFC3339),
				SMTPResponse:    "250 OK",
			}); err != nil {
				return err
			}

			if flags.jsonOutput {
				return printJSON(map[string]any{
					"mode":       "live",
					"to":         contact.Email,
					"message_id": actualMsgID,
				})
			}
			fmt.Printf("send: sent to %s, message-id %s\n", contact.Email, actualMsgID)
			return nil
		},
	}

	cmd.Flags().Int64Var(&prospectID, "prospect", 0, "send for one approved prospect")
	cmd.Flags().BoolVar(&next, "next", false, "send for the oldest approved prospect")
	cmd.Flags().BoolVar(&live, "live", false, "send for real; without it, dry run")
	cmd.Flags().BoolVar(&allowPrimaryDomain, "allow-primary-domain", false, "bypass the protected domain guard")
	return cmd
}

func printPreparedPreview(pm *send.PreparedMessage, dryRun bool) {
	if dryRun {
		fmt.Println("send: dry run, nothing sent")
	} else {
		fmt.Println("send: preparing live send")
	}
	fmt.Printf("  from       %s <%s>\n", pm.FromName, pm.FromAddress)
	fmt.Printf("  to         %s <%s>\n", pm.ToName, pm.ToAddress)
	fmt.Printf("  subject    %s\n", pm.Subject)
	fmt.Printf("  message-id %s\n", pm.MessageID)
	fmt.Println("  --- body ---")
	for _, line := range strings.Split(pm.Body, "\n") {
		if line == "" {
			fmt.Println()
		} else {
			fmt.Printf("  %s\n", line)
		}
	}
	fmt.Println("  --- end ---")
}
