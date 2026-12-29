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
	CountSendsOnDateForProfile(profile, sentOn string) (int, error)
	CountSendsToSiteHostOnDateForProfile(profile, siteHost, sentOn string) (int, error)
	LastSendTime() (time.Time, error)
	InsertSendAttempt(a store.SendAttempt) error
}

// GuardInput carries all data needed to evaluate the 10 send guards in order.
type GuardInput struct {
	Config             *config.Config
	Profile            config.Profile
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
	Proceed    bool
	DryRun     bool
	CapCounted bool
	Outcome    string
	Err        error
}

// CheckGuards evaluates every guard in section 16 in exact order (cheap checks
// first, typed confirmation last) and records a send_attempts row for every
// refusal or dry run.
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

	// 5. protected domain (across every profile)
	fromDomain := config.EmailDomain(in.Profile.FromAddress)
	if !in.AllowPrimaryDomain && fromDomain != "" {
		for _, pd := range in.Config.ProtectedDomains {
			if strings.EqualFold(strings.TrimSpace(pd), fromDomain) {
				reason := fmt.Sprintf(
					"profile %s sends from %s, which is a protected domain.\nA cold email complaint lands on the domain that carries your work mail.\nSend from the dedicated profile, or pass --allow-primary-domain if you accept the risk.",
					in.Profile.Name, fromDomain,
				)
				return refuse("blocked_primary_domain", reason)
			}
		}
	}

	// 6. send window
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

	// 7. daily cap (per profile, clamped to 50)
	today := now.Format("2006-01-02")
	capLimit := in.Profile.DailyCap
	if capLimit > 50 {
		capLimit = 50
	}
	if in.Store != nil {
		sentToday, err := in.Store.CountSendsOnDateForProfile(in.Profile.Name, today)
		if err != nil {
			return GuardOutcome{Outcome: "error", Err: err}
		}
		if sentToday >= capLimit {
			return refuse("blocked_cap", fmt.Sprintf("daily cap reached for profile %s (%d of %d)", in.Profile.Name, sentToday, capLimit))
		}
	}

	// 8. per business domain cap (per profile, counts site_host, skipped for freemail)
	rcptDomain := config.EmailDomain(in.Contact.Email)
	siteHost := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(in.Business.WebsiteHost), "www."))
	capCounted := false
	if !enrich.IsFreeMail(rcptDomain) && siteHost != "" {
		capCounted = true
		domCap := in.Profile.PerDomainCap
		if domCap > 2 {
			domCap = 2
		}
		if in.Store != nil {
			domSent, err := in.Store.CountSendsToSiteHostOnDateForProfile(in.Profile.Name, siteHost, today)
			if err != nil {
				return GuardOutcome{Outcome: "error", Err: err}
			}
			if domSent >= domCap {
				return refuse("blocked_domain_cap", fmt.Sprintf("per-domain cap reached for %s on profile %s (%d of %d)", siteHost, in.Profile.Name, domSent, domCap))
			}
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

	// 10. typed confirmation (last, right before SMTP)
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

	return GuardOutcome{Proceed: true, CapCounted: capCounted}
}
