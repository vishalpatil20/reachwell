package enrich

import (
	"net/mail"
	"strings"
)

var freeMailDomains = map[string]bool{
	"gmail.com":      true,
	"googlemail.com": true,
	"yahoo.com":      true,
	"yahoo.co.in":    true,
	"outlook.com":    true,
	"hotmail.com":    true,
	"rediffmail.com": true,
}

var patternLocals = []string{
	"info",
	"contact",
	"hello",
	"enquiries",
	"office",
	"admin",
}

// IsFreeMail reports whether domain is a known free-mail provider.
func IsFreeMail(domain string) bool {
	return freeMailDomains[strings.ToLower(strings.TrimSpace(domain))]
}

// PatternContact is a generated fallback email candidate.
type PatternContact struct {
	Email   string
	Pattern string
}

// GeneratePatterns generates up to 3 pattern addresses on websiteHost.
// Never generates patterns on free-mail domains.
func GeneratePatterns(websiteHost string) []PatternContact {
	host := strings.ToLower(strings.TrimSpace(websiteHost))
	host = strings.TrimPrefix(host, "www.")
	if host == "" || !strings.Contains(host, ".") || IsFreeMail(host) {
		return nil
	}
	var out []PatternContact
	for _, local := range patternLocals {
		addr := local + "@" + host
		if !isValidCandidate(addr) {
			continue
		}
		if _, err := mail.ParseAddress(addr); err != nil {
			continue
		}
		out = append(out, PatternContact{
			Email:   addr,
			Pattern: local,
		})
		if len(out) >= 3 {
			break
		}
	}
	return out
}
