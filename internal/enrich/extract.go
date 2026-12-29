package enrich

import (
	"io"
	"net/url"
	"regexp"
	"strings"

	"golang.org/x/net/html"
)

var emailRe = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)

var rejectedExtensions = []string{
	".png", ".jpg", ".jpeg", ".gif", ".svg", ".webp", ".css", ".js",
}

var rejectedDomains = map[string]bool{
	"example.com":               true,
	"sentry.io":                 true,
	"wixpress.com":              true,
	"sentry-next.wixpress.com":  true,
}

// FoundAddress represents an email extracted from a web page.
type FoundAddress struct {
	Email   string
	Source  string // "mailto" or "visible"
	PageURL string
}

// ExtractFromHTML parses r with golang.org/x/net/html and returns valid email
// addresses in order: mailto: links first, then visible text matches.
func ExtractFromHTML(r io.Reader, pageURL string) ([]FoundAddress, error) {
	doc, err := html.Parse(r)
	if err != nil {
		return nil, err
	}

	var mailtos []FoundAddress
	var visibles []FoundAddress
	seen := map[string]bool{}

	var walk func(n *html.Node, skipText bool)
	walk = func(n *html.Node, skipText bool) {
		if n.Type == html.ElementNode {
			tag := strings.ToLower(n.Data)
			if tag == "script" || tag == "style" || tag == "noscript" {
				skipText = true
			}
			if tag == "a" {
				for _, attr := range n.Attr {
					if strings.ToLower(attr.Key) == "href" {
						href := strings.TrimSpace(attr.Val)
						if len(href) >= 7 && strings.EqualFold(href[:7], "mailto:") {
							raw := href[7:]
							if q := strings.IndexByte(raw, '?'); q >= 0 {
								raw = raw[:q]
							}
							if unesc, err := url.PathUnescape(raw); err == nil {
								raw = unesc
							}
							for _, part := range strings.Split(raw, ",") {
								addr := strings.ToLower(strings.TrimSpace(part))
								if isValidCandidate(addr) && !seen[addr] {
									seen[addr] = true
									mailtos = append(mailtos, FoundAddress{
										Email:   addr,
										Source:  "mailto",
										PageURL: pageURL,
									})
								}
							}
						}
					}
				}
			}
		} else if n.Type == html.TextNode && !skipText {
			matches := emailRe.FindAllString(n.Data, -1)
			for _, m := range matches {
				addr := strings.ToLower(strings.TrimSpace(m))
				if isValidCandidate(addr) && !seen[addr] {
					seen[addr] = true
					visibles = append(visibles, FoundAddress{
						Email:   addr,
						Source:  "visible",
						PageURL: pageURL,
					})
				}
			}
		}

		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, skipText)
		}
	}
	walk(doc, false)

	return append(mailtos, visibles...), nil
}

func isValidCandidate(email string) bool {
	if email == "" || len(email) > 254 {
		return false
	}
	if strings.Contains(email, "..") {
		return false
	}
	at := strings.IndexByte(email, '@')
	if at <= 0 || at != strings.LastIndexByte(email, '@') || at == len(email)-1 {
		return false
	}
	local := email[:at]
	domain := email[at+1:]

	if strings.HasPrefix(local, ".") || strings.HasSuffix(local, ".") {
		return false
	}
	if strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") || !strings.Contains(domain, ".") {
		return false
	}
	if local == "noreply" || local == "no-reply" {
		return false
	}
	if rejectedDomains[domain] {
		return false
	}
	for _, ext := range rejectedExtensions {
		if strings.HasSuffix(email, ext) {
			return false
		}
	}
	return true
}

// SelectPrimaryIndex chooses the primary contact index from found addresses:
// first address on websiteHost, otherwise index 0. Returns -1 if empty.
func SelectPrimaryIndex(found []FoundAddress, websiteHost string) int {
	if len(found) == 0 {
		return -1
	}
	host := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(websiteHost), "www."))
	for i, f := range found {
		if at := strings.LastIndexByte(f.Email, '@'); at >= 0 {
			d := strings.ToLower(f.Email[at+1:])
			if d == host || strings.HasSuffix(d, "."+host) {
				return i
			}
		}
	}
	return 0
}
