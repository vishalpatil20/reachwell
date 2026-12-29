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
	var (
		dryRun      bool
		profileName string
	)

	cmd := &cobra.Command{
		Use:   "track",
		Short: "Watch inbox across profiles for replies and unsubscribes and stop sequences",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, st, err := loadConfigAndStore(flags)
			if err != nil {
				return err
			}
			defer st.Close()

			var profiles []config.Profile
			if profileName != "" {
				p, err := cfg.ProfileByName(profileName)
				if err != nil {
					return err
				}
				profiles = []config.Profile{*p}
			} else {
				for _, p := range cfg.Profiles {
					if strings.TrimSpace(p.IMAPHost) != "" {
						profiles = append(profiles, p)
					}
				}
			}
			if len(profiles) == 0 {
				return newRefusedError("no profile has imap_host configured")
			}

			since := time.Now().In(cfg.Location()).AddDate(0, 0, -7)
			totalUnseen := 0
			totalMatched := 0
			totalIgnored := 0
			totalUnsubscribed := 0
			var perProfile []map[string]any

			var runID int64
			if !dryRun {
				runID, _ = st.StartRun("track", profileName)
			}

			for _, p := range profiles {
				if strings.TrimSpace(p.IMAPHost) == "" {
					return newRefusedError("imap_host is not configured for profile %s", p.Name)
				}
				if strings.TrimSpace(p.SMTPUsername) == "" {
					return newRefusedError("smtp_username is not configured for profile %s", p.Name)
				}
				imapPass := p.IMAPPassword()
				if imapPass == "" {
					return newRefusedError("%s is not set", config.EnvIMAPPassword(p.Name))
				}

				unseenCount, msgs, err := track.FetchUnseen(
					p.IMAPHost, p.IMAPPort, p.SMTPUsername, imapPass, p.IMAPMailbox, since, dryRun,
				)
				if err != nil {
					return err
				}
				totalUnseen += unseenCount

				if dryRun {
					perProfile = append(perProfile, map[string]any{
						"profile": p.Name,
						"imap":    "ok",
						"unseen":  unseenCount,
						"matched": 0,
					})
					if !flags.jsonOutput {
						fmt.Printf("track: profile %s imap ok, %d unseen, 0 matched\n", p.Name, unseenCount)
					}
					continue
				}

				matched := 0
				ignored := 0
				unsub := 0
				for _, m := range msgs {
					prospectID, sendID, err := matchMessage(st, m, p.Name)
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
						unsub++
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
				totalMatched += matched
				totalIgnored += ignored
				totalUnsubscribed += unsub
				perProfile = append(perProfile, map[string]any{
					"profile":      p.Name,
					"unseen":       unseenCount,
					"matched":      matched,
					"ignored":      ignored,
					"unsubscribed": unsub,
				})
			}

			if dryRun {
				if flags.jsonOutput {
					return printJSON(map[string]any{
						"dry_run":  true,
						"profiles": perProfile,
					})
				}
				fmt.Println("track: dry run, nothing written")
				return nil
			}

			summary := fmt.Sprintf("unseen %d, matched %d, ignored %d, unsubscribed %d",
				totalUnseen, totalMatched, totalIgnored, totalUnsubscribed)
			_ = st.FinishRun(runID, summary)

			if flags.jsonOutput {
				return printJSON(map[string]any{
					"unseen":       totalUnseen,
					"matched":      totalMatched,
					"ignored":      totalIgnored,
					"unsubscribed": totalUnsubscribed,
					"profiles":     perProfile,
				})
			}
			fmt.Printf("track: %s\n", summary)
			return nil
		},
	}

	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "connect and count unseen messages, write nothing")
	cmd.Flags().StringVar(&profileName, "profile", "", "read one profile's mailbox instead of every profile")
	return cmd
}

func matchMessage(st *store.Store, m track.Message, profileName string) (prospectID int64, sendID *int64, err error) {
	// 1. Match In-Reply-To / References against sends of this profile first, then any profile.
	for _, scope := range []string{profileName, ""} {
		if m.InReplyTo != "" {
			if snd, err := st.FindSendByMessageID(m.InReplyTo, scope); err != nil {
				return 0, nil, err
			} else if snd != nil {
				id := snd.ID
				return snd.ProspectID, &id, nil
			}
		}
		for _, ref := range m.References {
			if snd, err := st.FindSendByMessageID(ref, scope); err != nil {
				return 0, nil, err
			} else if snd != nil {
				id := snd.ID
				return snd.ProspectID, &id, nil
			}
		}
	}
	// 2. Fallback: match sender address against contacts.email.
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
