package cli

import (
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/vishalpatil20/reachwell/internal/config"
	"github.com/vishalpatil20/reachwell/internal/store"
	"github.com/vishalpatil20/reachwell/internal/track"
)

func newTrackCmd(flags *rootFlags) *cobra.Command {
	var dryRun bool

	cmd := &cobra.Command{
		Use:   "track",
		Short: "Watch inbox for replies and unsubscribes and stop sequences",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, st, err := loadConfigAndStore(flags)
			if err != nil {
				return err
			}
			defer st.Close()

			if strings.TrimSpace(cfg.IMAPHost) == "" {
				return newRefusedError("imap_host is not configured")
			}
			if strings.TrimSpace(cfg.SMTPUsername) == "" {
				return newRefusedError("smtp_username is not configured")
			}
			imapPass := cfg.IMAPPassword()
			if imapPass == "" {
				return newRefusedError("%s is not set", config.EnvIMAPPassword())
			}

			since := time.Now().In(cfg.Location()).AddDate(0, 0, -7)
			unseenCount, msgs, err := track.FetchUnseen(
				cfg.IMAPHost, cfg.IMAPPort, cfg.SMTPUsername, imapPass, cfg.IMAPMailbox, since, dryRun,
			)
			if err != nil {
				return err
			}

			if dryRun {
				if flags.jsonOutput {
					return printJSON(map[string]any{
						"imap":    "ok",
						"unseen":  unseenCount,
						"matched": 0,
						"dry_run": true,
					})
				}
				fmt.Printf("track: imap ok, %d unseen, 0 matched\n", unseenCount)
				return nil
			}

			runID, err := st.StartRun("track", "")
			if err != nil {
				return err
			}

			matched := 0
			ignored := 0
			unsubscribed := 0

			for _, m := range msgs {
				prospectID, sendID, err := matchMessage(st, m)
				if err != nil {
					return err
				}
				if prospectID == 0 {
					ignored++
					continue
				}

				cls := track.Classify(m)
				recAt := m.ReceivedAt
				if recAt.IsZero() {
					recAt = time.Now()
				}
				inserted, err := st.InsertReplyAndStop(store.Reply{
					ProspectID:  prospectID,
					SendID:      sendID,
					MessageID:   m.MessageID,
					InReplyTo:   m.InReplyTo,
					FromAddress: m.FromAddress,
					Subject:     m.Subject,
					ReceivedAt:  st.FormatTime(recAt),
					Snippet:     track.Snippet(m.Body, 240),
					IsAuto:      cls.IsAuto,
					Kind:        cls.Kind,
				})
				if err != nil {
					return err
				}
				if !inserted {
					continue
				}
				matched++
				if cls.Kind == "unsubscribe" {
					unsubscribed++
					if !flags.jsonOutput {
						fmt.Printf("unsubscribed: %s\n", m.FromAddress)
					}
				} else if !flags.jsonOutput {
					autoSuffix := ""
					if cls.IsAuto {
						autoSuffix = " (auto)"
					}
					fmt.Printf("reply: %s %q%s\n", m.FromAddress, m.Subject, autoSuffix)
				}
			}

			summary := fmt.Sprintf("unseen %d, matched %d, ignored %d, unsubscribed %d",
				unseenCount, matched, ignored, unsubscribed)
			_ = st.FinishRun(runID, summary)

			if flags.jsonOutput {
				return printJSON(map[string]any{
					"unseen":       unseenCount,
					"matched":      matched,
					"ignored":      ignored,
					"unsubscribed": unsubscribed,
				})
			}
			fmt.Printf("track: %s\n", summary)
			return nil
		},
	}

	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "connect and count unseen messages, write nothing")
	return cmd
}

func matchMessage(st *store.Store, m track.Message) (prospectID int64, sendID *int64, err error) {
	// 1. Match In-Reply-To against sends.message_id.
	if m.InReplyTo != "" {
		if snd, err := st.FindSendByMessageID(m.InReplyTo); err != nil {
			return 0, nil, err
		} else if snd != nil {
			id := snd.ID
			return snd.ProspectID, &id, nil
		}
	}
	// 2. Match any value in References against sends.message_id.
	for _, ref := range m.References {
		if snd, err := st.FindSendByMessageID(ref); err != nil {
			return 0, nil, err
		} else if snd != nil {
			id := snd.ID
			return snd.ProspectID, &id, nil
		}
	}
	// 3. Fallback: match sender address against contacts.email.
	if m.FromAddress != "" {
		pid, err := st.FindProspectByContactEmail(m.FromAddress)
		if err != nil {
			return 0, nil, err
		}
		if pid > 0 {
			return pid, nil, nil
		}
	}
	return 0, nil, nil
}
