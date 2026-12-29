package track

import (
	"net/mail"
	"regexp"
	"strings"
	"time"
)

var autoReplySubjectRe = regexp.MustCompile(`(?i)^(auto(matic)?[ -]?reply|out of (the )?office|abwesenheit)`)

var unsubscribePhrases = []string{
	"unsubscribe",
	"remove me",
	"opt out",
	"opt-out",
	"stop emailing",
}

// Message holds the parsed fields from an inbound IMAP message.
type Message struct {
	MessageID   string
	InReplyTo   string
	References  []string
	FromAddress string
	Subject     string
	ReceivedAt  time.Time
	Headers     mail.Header
	Body        string
}

// Classification is the result of classifying an inbound message.
type Classification struct {
	IsAuto bool
	Kind   string // "reply" or "unsubscribe"
}

// Classify inspects headers, subject, and the first 500 characters of the body
// to classify a message as a normal reply, auto-reply, or unsubscribe request.
func Classify(m Message) Classification {
	cls := Classification{
		Kind: "reply",
	}

	// Auto-reply / out-of-office detection.
	if m.Headers != nil {
		if v := strings.TrimSpace(m.Headers.Get("Auto-Submitted")); v != "" && !strings.EqualFold(v, "no") {
			cls.IsAuto = true
		}
		if strings.TrimSpace(m.Headers.Get("X-Autoreply")) != "" {
			cls.IsAuto = true
		}
		if strings.TrimSpace(m.Headers.Get("X-Autorespond")) != "" {
			cls.IsAuto = true
		}
	}
	if autoReplySubjectRe.MatchString(strings.TrimSpace(m.Subject)) {
		cls.IsAuto = true
	}

	// Unsubscribe detection on the first 500 characters of the body.
	prefix := m.Body
	if len(prefix) > 500 {
		prefix = prefix[:500]
	}
	lower := strings.ToLower(prefix)
	for _, phrase := range unsubscribePhrases {
		if strings.Contains(lower, phrase) {
			cls.Kind = "unsubscribe"
			break
		}
	}

	return cls
}

// Snippet returns a single-line excerpt of body up to maxLen characters.
func Snippet(body string, maxLen int) string {
	s := strings.Join(strings.Fields(body), " ")
	if len(s) > maxLen {
		return s[:maxLen]
	}
	return s
}
