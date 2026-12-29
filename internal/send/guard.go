package send

import (
	"bufio"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/vishalpatil20/reachwell/internal/config"
	"github.com/vishalpatil20/reachwell/internal/enrich"
	"github.com/vishalpatil20/reachwell/internal/store"
)

// GuardStore is the minimal store interface required by the send guards.
type GuardStore interface {
	IsSuppressed(email string) (bool, error)
	CountSendsOnDate(sentOn string) (int, error)
	CountSendsToDomainOnDate(domain, sentOn string) (int, error)
	LastSendTime() (time.Time, error)
	InsertSendAttempt(a store.SendAttempt) error
}

// GuardInput carries all data needed to evaluate the 10 send guards in order.
type GuardInput struct {
	Config             *config.Config
	Store              GuardStore
	Now                time.Time
	Prospect           store.Prospect
	Business           store.Business
	Contact            *store.Contact
	Draft              *store.Draft
	Live               bool
	AllowPrimaryDomain bool
	ConfirmIn          io.Reader
	ConfirmPrompt      func()
}

// GuardOutcome describes the result of running the 10 guards.
type GuardOutcome struct {
	Proceed bool
	DryRun  bool
	Outcome string
	Err     error
}

// CapDomain returns the domain key used for per-domain daily caps and sends.recipient_domain.
// When the recipient address is on a free-mail provider (e.g. gmail.com), it counts against
// the business's own website_host instead so unrelated local businesses sharing gmail.com
// do not block each other. Returns "" if the recipient is free-mail and websiteHost is empty.
func CapDomain(recipientEmail, websiteHost string) string {
	rcptDomain := emailDomain(recipientEmail)
	if rcptDomain == "" {
		return ""
	}
	if enrich.IsFreeMail(rcptDomain) {
		host := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(websiteHost), "www."))
		return host
	}
	return rcptDomain
}

// CheckGuards evaluates every guard in order (cheap checks before typed confirmation)
// and records a send_attempts row for every refusal or dry run.
func CheckGuards(in GuardInput) GuardOutcome {
	loc := in.Config.Location()
	now := in.Now.In(loc)
	mode := "dry_run"
	if in.Live {
		mode = "live"
	}

	var contactID *int64
	if in.Contact != nil && in.Contact.ID > 0 {
		id := in.Contact.ID
		contactID = &id
	}

	record := func(outcome, detail string) {
		if in.Store != nil {
			_ = in.Store.InsertSendAttempt(store.SendAttempt{
				ProspectID: in.Prospect.ID,
				ContactID:  contactID,
				At:         now.Format(time.RFC3339),
				Mode:       mode,
				Outcome:    outcome,
				Detail:     detail,
			})
		}
	}

	refuse := func(outcome, reason string) GuardOutcome {
		record(outcome, reason)
		return GuardOutcome{
			Proceed: false,
			Outcome: outcome,
			Err:     &config.RefusedError{Reason: reason},
		}
	}

	// 1. approved draft
	if in.Draft == nil || in.Draft.State != "approved" {
		st := "none"
		if in.Draft != nil {
			st = in.Draft.State
		}
		return refuse("blocked_not_approved", fmt.Sprintf("prospect %d draft is not approved (state: %s)", in.Prospect.ID, st))
	}

	// 2. contact state
	if in.Contact == nil || in.Contact.Verification != "valid" {
		st := "none"
		if in.Contact != nil {
			st = in.Contact.Verification
		}
		return refuse("blocked_contact_state", fmt.Sprintf("primary contact is not valid (state: %s)", st))
	}

	// 3. suppression
	if in.Store != nil {
		sup, err := in.Store.IsSuppressed(in.Contact.Email)
		if err != nil {
			return GuardOutcome{Outcome: "error", Err: err}
		}
		if sup {
			return refuse("blocked_suppression", fmt.Sprintf("recipient %s is on the suppression list", in.Contact.Email))
		}
	}

	// 4. live or dry run: a live send cannot happen without --live
	if !in.Live {
		record("dry_run", in.Contact.Email)
		return GuardOutcome{
			Proceed: false,
			DryRun:  true,
			Outcome: "dry_run",
		}
	}

	// 5. send window
	if in.Config.WeekdaysOnly {
		wd := now.Weekday()
		if wd == time.Saturday || wd == time.Sunday {
			return refuse("blocked_window", fmt.Sprintf("send refused on weekend (%s)", wd))
		}
	}
	startT, err1 := time.Parse("15:04", in.Config.SendWindowStart)
	endT, err2 := time.Parse("15:04", in.Config.SendWindowEnd)
	if err1 == nil && err2 == nil {
		curMin := now.Hour()*60 + now.Minute()
		startMin := startT.Hour()*60 + startT.Minute()
		endMin := endT.Hour()*60 + endT.Minute()
		if curMin < startMin || curMin > endMin {
			return refuse("blocked_window", fmt.Sprintf("local time %s is outside send window %s-%s",
				now.Format("15:04"), in.Config.SendWindowStart, in.Config.SendWindowEnd))
		}
	}

	// 6. protected domain
	fromDomain := emailDomain(in.Config.FromAddress)
	if !in.AllowPrimaryDomain && fromDomain != "" {
		for _, pd := range in.Config.ProtectedDomains {
			if strings.EqualFold(strings.TrimSpace(pd), fromDomain) {
				reason := fmt.Sprintf(
					"from_address is on the protected domain %s.\nA cold email complaint lands on the domain that carries your work mail.\nSend from a separate domain or subdomain, or pass --allow-primary-domain if you accept the risk.",
					fromDomain,
				)
				return refuse("blocked_primary_domain", reason)
			}
		}
	}

	// 7. daily cap (clamped to 50)
	today := now.Format("2006-01-02")
	capLimit := in.Config.DailyCap
	if capLimit > 50 {
		capLimit = 50
	}
	if in.Store != nil {
		sentToday, err := in.Store.CountSendsOnDate(today)
		if err != nil {
			return GuardOutcome{Outcome: "error", Err: err}
		}
		if sentToday >= capLimit {
			return refuse("blocked_cap", fmt.Sprintf("daily cap reached (%d of %d)", sentToday, capLimit))
		}
	}

	// 8. per domain cap (max 2), keyed by business website_host for free-mail recipients
	capDom := CapDomain(in.Contact.Email, in.Business.WebsiteHost)
	domCap := in.Config.PerDomainCap
	if domCap > 2 {
		domCap = 2
	}
	if in.Store != nil && capDom != "" {
		domSent, err := in.Store.CountSendsToDomainOnDate(capDom, today)
		if err != nil {
			return GuardOutcome{Outcome: "error", Err: err}
		}
		if domSent >= domCap {
			return refuse("blocked_domain_cap", fmt.Sprintf("per-domain cap reached for %s (%d of %d)", capDom, domSent, domCap))
		}
	}

	// 9. minimum gap
	if in.Store != nil && in.Config.MinGapSeconds > 0 {
		lastSent, err := in.Store.LastSendTime()
		if err != nil {
			return GuardOutcome{Outcome: "error", Err: err}
		}
		if !lastSent.IsZero() {
			elapsed := now.Sub(lastSent)
			minGap := time.Duration(in.Config.MinGapSeconds) * time.Second
			if elapsed < minGap {
				return refuse("blocked_gap", fmt.Sprintf("last live send was %ds ago, minimum gap is %ds", int(elapsed.Seconds()), in.Config.MinGapSeconds))
			}
		}
	}

	// 10. typed confirmation (last, only after all cheap checks pass)
	if in.ConfirmPrompt != nil {
		in.ConfirmPrompt()
	}
	confirmed := false
	if in.ConfirmIn != nil {
		sc := bufio.NewScanner(in.ConfirmIn)
		if sc.Scan() && sc.Text() == "SEND FOR REAL" {
			confirmed = true
		}
	}
	if !confirmed {
		return refuse("refused_confirmation", "confirmation not given, nothing sent")
	}

	return GuardOutcome{Proceed: true}
}

func emailDomain(addr string) string {
	addr = strings.TrimSpace(addr)
	if at := strings.LastIndexByte(addr, '@'); at >= 0 && at+1 < len(addr) {
		return strings.ToLower(addr[at+1:])
	}
	return ""
}
