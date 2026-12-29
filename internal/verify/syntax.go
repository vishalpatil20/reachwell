package verify

import (
	"net/mail"
	"strings"
)

// CheckSyntax validates an email address without network access.
// Returns (local, domain, ok).
func CheckSyntax(raw string) (string, string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > 254 {
		return "", "", false
	}
	list, err := mail.ParseAddressList(s)
	if err != nil || len(list) != 1 {
		return "", "", false
	}
	addr, err := mail.ParseAddress(s)
	if err != nil || addr.Address != s {
		return "", "", false
	}
	if strings.Contains(s, "..") {
		return "", "", false
	}
	at := strings.IndexByte(s, '@')
	if at <= 0 || at != strings.LastIndexByte(s, '@') || at == len(s)-1 {
		return "", "", false
	}
	local := s[:at]
	domain := strings.ToLower(s[at+1:])
	if strings.HasPrefix(local, ".") || strings.HasSuffix(local, ".") {
		return "", "", false
	}
	if strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") || !strings.Contains(domain, ".") {
		return "", "", false
	}
	return local, domain, true
}
