package cli

import (
	"context"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/vishalpatil20/reachwell/internal/store"
	"github.com/vishalpatil20/reachwell/internal/verify"
)

func newVerifyCmd(flags *rootFlags) *cobra.Command {
	var (
		limit     int
		probeFrom string
	)

	cmd := &cobra.Command{
		Use:   "verify",
		Short: "Verify unverified contact addresses via syntax, MX, and SMTP RCPT probe",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if limit < 1 || limit > 100 {
				return newUsageError("--limit must be between 1 and 100")
			}

			cfg, st, err := loadConfigAndStore(flags)
			if err != nil {
				return err
			}
			defer st.Close()

			if strings.TrimSpace(probeFrom) == "" {
				probeFrom = cfg.ProbeFrom
			}
			if strings.TrimSpace(probeFrom) == "" {
				probeFrom = cfg.FromAddress
			}

			runID, err := st.StartRun("verify", fmt.Sprintf("--limit %d", limit))
			if err != nil {
				return err
			}

			contacts, err := st.ListUnverifiedContacts(limit)
			if err != nil {
				return err
			}

			protectedSet := map[string]bool{}
			for _, d := range cfg.ProtectedDomains {
				protectedSet[strings.ToLower(strings.TrimSpace(d))] = true
			}

			mxCache := verify.NewMXCache(nil)
			ctx := context.Background()

			checked := 0
			validCount := 0
			riskyCount := 0
			invalidCount := 0
			unknownCount := 0
			blockedCount := 0

			consecutiveBlocked := 0
			port25Blocked := false
			warnedPort25 := false

			affectedProspects := map[int64]bool{}
			hostLastProbe := map[string]time.Time{}
			var hostMu sync.Mutex
			sem := make(chan struct{}, 2) // at most 2 probes in flight

			recordResult := func(c store.Contact, status, note, mxHost string) error {
				if err := st.UpdateContactVerification(c.ID, status, note, mxHost); err != nil {
					return err
				}
				affectedProspects[c.ProspectID] = true
				checked++
				switch status {
				case "valid":
					validCount++
				case "risky":
					riskyCount++
				case "invalid":
					invalidCount++
				case "unknown":
					unknownCount++
				case "blocked":
					blockedCount++
				}
				return nil
			}

			now := time.Now()
			for _, c := range contacts {
				// Never re-probe a contact verified within 30 days.
				if c.VerifiedAt != "" {
					if t, err := time.Parse(time.RFC3339, c.VerifiedAt); err == nil && now.Sub(t) < 30*24*time.Hour {
						continue
					}
				}

				// Never probe suppressed addresses.
				sup, err := st.IsSuppressed(c.Email)
				if err != nil {
					return err
				}
				if sup {
					_ = st.UpdateProspectState(c.ProspectID, "suppressed", "contact on suppression list")
					if err := recordResult(c, "blocked", "suppressed", ""); err != nil {
						return err
					}
					continue
				}

				// Step 1: syntax
				_, domain, ok := verify.CheckSyntax(c.Email)
				if !ok {
					if err := recordResult(c, "invalid", "syntax", ""); err != nil {
						return err
					}
					continue
				}

				// Never probe protected domains.
				if protectedSet[domain] {
					if err := recordResult(c, "blocked", "protected_domain", ""); err != nil {
						return err
					}
					continue
				}

				// Step 2: MX lookup (cached per domain)
				mxRes := mxCache.Lookup(ctx, domain)
				if mxRes.Status == "invalid" {
					if err := recordResult(c, "invalid", mxRes.Note, ""); err != nil {
						return err
					}
					continue
				}

				if port25Blocked {
					if err := recordResult(c, "risky", "mx_only_port25_blocked", mxRes.Host); err != nil {
						return err
					}
					continue
				}

				// Enforce at least 1s between probes to the same MX host and max 2 in flight.
				sem <- struct{}{}
				hostMu.Lock()
				if last, ok := hostLastProbe[mxRes.Host]; ok {
					if wait := time.Second - time.Since(last); wait > 0 {
						hostMu.Unlock()
						time.Sleep(wait)
						hostMu.Lock()
					}
				}
				hostLastProbe[mxRes.Host] = time.Now()
				hostMu.Unlock()

				probeRes := verify.ProbeSMTP(ctx, net.JoinHostPort(mxRes.Host, "25"), nil, probeFrom, c.Email)
				<-sem

				if probeRes.Status == "blocked" {
					consecutiveBlocked++
					if consecutiveBlocked >= 3 {
						port25Blocked = true
						if !warnedPort25 {
							warnedPort25 = true
							fmt.Fprintln(os.Stderr, "warning: port 25 is blocked on this network; addresses are marked risky, not valid, until a probe succeeds")
						}
					}
				} else {
					consecutiveBlocked = 0
				}

				if err := recordResult(c, probeRes.Status, probeRes.Note, mxRes.Host); err != nil {
					return err
				}
			}

			for pid := range affectedProspects {
				if err := st.RefreshProspectAfterVerification(pid); err != nil {
					return err
				}
			}

			summary := fmt.Sprintf("checked %d, valid %d, risky %d, invalid %d, unknown %d, blocked %d",
				checked, validCount, riskyCount, invalidCount, unknownCount, blockedCount)
			_ = st.FinishRun(runID, summary)

			if flags.jsonOutput {
				return printJSON(map[string]any{
					"checked": checked,
					"valid":   validCount,
					"risky":   riskyCount,
					"invalid": invalidCount,
					"unknown": unknownCount,
					"blocked": blockedCount,
				})
			}
			fmt.Printf("verify: %s\n", summary)
			return nil
		},
	}

	cmd.Flags().IntVar(&limit, "limit", 25, "maximum contacts to verify (max 100)")
	cmd.Flags().StringVar(&probeFrom, "probe-from", "", "MAIL FROM address for SMTP probe (defaults to config probe_from)")
	return cmd
}
