package write

import (
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// Record holds every business, evidence, and agency field that a draft may reference.
type Record struct {
	BusinessName, Category, Area, Address, WebsiteHost string
	Rating, ReviewCount                                string
	Query, Assistants, Rivals, PageURL, Why, Captured  string
	FromName, AgencyName, AgencyContact, Unsubscribe   string
}

// BadToken represents an ungrounded name or number found in a draft.
type BadToken struct {
	Text   string
	Kind   string // "name" or "number"
	Offset int
}

// Result is the output of Ground.
type Result struct {
	OK     bool
	Tokens []BadToken
}

var stopWords = map[string]bool{
	"the": true, "a": true, "an": true, "this": true, "that": true,
	"these": true, "those": true, "it": true, "its": true, "if": true,
	"in": true, "on": true, "at": true, "for": true, "and": true,
	"but": true, "or": true, "so": true, "not": true, "no": true,
	"yes": true, "i": true, "we": true, "you": true, "they": true,
	"there": true, "here": true, "your": true, "our": true, "my": true,
	"when": true, "while": true, "since": true, "because": true, "please": true,
	"thanks": true, "thank": true, "hi": true, "hello": true, "best": true,
	"regards": true, "today": true, "tomorrow": true, "yesterday": true,
	"monday": true, "tuesday": true, "wednesday": true, "thursday": true,
	"friday": true, "saturday": true, "sunday": true,
	"january": true, "february": true, "march": true, "april": true,
	"may": true, "june": true, "july": true, "august": true,
	"september": true, "october": true, "november": true, "december": true,
	"jan": true, "feb": true, "mar": true, "apr": true, "jun": true,
	"jul": true, "aug": true, "sep": true, "oct": true, "nov": true, "dec": true,
	"as": true, "by": true, "from": true, "to": true, "of": true,
	"with": true, "about": true, "into": true, "after": true, "before": true,
	"also": true, "just": true, "only": true, "most": true, "some": true,
	"many": true, "both": true, "each": true, "every": true, "all": true,
	"one": true, "two": true, "three": true, "happy": true, "let": true,
	"would": true, "could": true, "should": true, "can": true, "will": true,
	"have": true, "has": true, "had": true, "are": true, "is": true,
	"was": true, "were": true, "be": true, "been": true, "do": true,
	"does": true, "did": true, "get": true, "got": true, "make": true,
	"made": true, "see": true, "saw": true, "look": true, "looked": true,
	"checked": true, "asked": true, "found": true, "noticed": true, "reason": true,
	"page": true, "site": true, "website": true, "search": true, "ai": true,
	"send": true, "reply": true, "quick": true, "note": true, "short": true,
	"clip": true, "watch": true, "video": true, "free": true, "no-charge": true,
}

var (
	nameRunRe   = regexp.MustCompile(`\b[A-Z][A-Za-z0-9&'\-]*(?:\.[A-Za-z0-9]+)*(?: [A-Z][A-Za-z0-9&'\-]*(?:\.[A-Za-z0-9]+)*)*`)
	numberRunRe = regexp.MustCompile(`(?:₹\s*)?[0-9][0-9,]*(?:\.[0-9]+)?%?`)
	urlRe       = regexp.MustCompile(`https?://\S+`)
)

// Ground checks that every proper name and number in subject and body traces back
// to Record. It runs completely offline with no network access.
func Ground(subject, body string, r Record) Result {
	wordsCorpus, numCorpus, rivalsExact := buildCorpus(r)

	// Prepare text with exempt lines (Hi, and unsubscribe line) and exact PageURL masked
	// with spaces of equal length so byte offsets stay accurate.
	full := subject + "\n\n" + body
	masked := maskExempt(full, r.Unsubscribe, r.PageURL)

	var bad []BadToken
	seen := map[string]bool{}

	// 1. Check number candidates.
	for _, loc := range numberRunRe.FindAllStringIndex(masked, -1) {
		raw := masked[loc[0]:loc[1]]
		norm := normalizeNumber(raw)
		if norm == "" {
			continue
		}
		if !numCorpus[norm] {
			key := "number:" + raw
			if !seen[key] {
				seen[key] = true
				bad = append(bad, BadToken{Text: raw, Kind: "number", Offset: loc[0]})
			}
		}
	}

	// 2. Check capitalised name candidates.
	for _, loc := range nameRunRe.FindAllStringIndex(masked, -1) {
		raw := strings.TrimRight(masked[loc[0]:loc[1]], ".,;:!?")
		if raw == "" {
			continue
		}
		lowerFull := strings.ToLower(raw)
		if rivalsExact[lowerFull] {
			continue
		}

		parts := strings.Fields(raw)
		allStop := true
		for _, p := range parts {
			pw := cleanWord(p)
			if pw != "" && !stopWords[pw] {
				allStop = false
				break
			}
		}
		if allStop {
			continue
		}

		grounded := true
		for _, p := range parts {
			pw := cleanWord(p)
			if pw == "" {
				continue
			}
			if wordsCorpus[pw] || stopWords[pw] {
				continue
			}
			grounded = false
			break
		}
		if !grounded {
			key := "name:" + raw
			if !seen[key] {
				seen[key] = true
				bad = append(bad, BadToken{Text: raw, Kind: "name", Offset: loc[0]})
			}
		}
	}

	return Result{
		OK:     len(bad) == 0,
		Tokens: bad,
	}
}

func maskExempt(text, unsubLine, pageURL string) string {
	buf := []byte(text)
	maskAll := func(needle string) {
		if needle == "" {
			return
		}
		start := 0
		for {
			idx := strings.Index(string(buf[start:]), needle)
			if idx < 0 {
				break
			}
			pos := start + idx
			for i := 0; i < len(needle); i++ {
				if buf[pos+i] != '\n' {
					buf[pos+i] = ' '
				}
			}
			start = pos + len(needle)
		}
	}

	// Exempt fixed unsubscribe line and exact stored PageURL.
	maskAll(unsubLine)
	if unsubLine != UnsubscribeLine {
		maskAll(UnsubscribeLine)
	}
	if strings.TrimSpace(pageURL) != "" {
		maskAll(strings.TrimSpace(pageURL))
	}

	// Exempt standalone "Hi," greeting line.
	lines := strings.Split(string(buf), "\n")
	offset := 0
	for _, line := range lines {
		if strings.TrimSpace(line) == "Hi," {
			for i := 0; i < len(line); i++ {
				buf[offset+i] = ' '
			}
		}
		offset += len(line) + 1
	}

	// Mask any remaining exact URLs that match PageURL case-insensitively.
	if strings.TrimSpace(pageURL) != "" {
		for _, loc := range urlRe.FindAllIndex(buf, -1) {
			u := strings.TrimRight(string(buf[loc[0]:loc[1]]), ".,;:!?)")
			if strings.EqualFold(u, strings.TrimSpace(pageURL)) {
				for i := loc[0]; i < loc[1]; i++ {
					buf[i] = ' '
				}
			}
		}
	}

	return string(buf)
}

func buildCorpus(r Record) (words map[string]bool, numbers map[string]bool, rivalsExact map[string]bool) {
	words = map[string]bool{}
	numbers = map[string]bool{}
	rivalsExact = map[string]bool{}

	addText := func(s string) {
		if strings.TrimSpace(s) == "" {
			return
		}
		// Extract numbers.
		for _, n := range numberRunRe.FindAllString(s, -1) {
			if norm := normalizeNumber(n); norm != "" {
				numbers[norm] = true
			}
		}
		// Split on whitespace and punctuation.
		for _, tok := range splitWords(s) {
			if tok != "" {
				words[tok] = true
			}
		}
	}

	addText(r.BusinessName)
	addText(r.Category)
	addText(r.Area)
	addText(r.Address)
	addText(r.WebsiteHost)
	addText(r.Rating)
	addText(r.ReviewCount)
	addText(r.Query)
	addText(r.Assistants)
	addText(r.Why)
	addText(r.FromName)
	addText(r.AgencyName)
	addText(r.AgencyContact)

	// Rivals: exact match and word splits.
	for _, rv := range strings.Split(r.Rivals, ",") {
		rv = strings.TrimSpace(rv)
		if rv == "" {
			continue
		}
		rivalsExact[strings.ToLower(rv)] = true
		addText(rv)
	}

	// PageURL: host, path segments, and words inside them.
	if rawURL := strings.TrimSpace(r.PageURL); rawURL != "" {
		addText(rawURL)
		if u, err := url.Parse(rawURL); err == nil {
			addText(u.Hostname())
			for _, seg := range strings.Split(u.Path, "/") {
				addText(seg)
			}
		}
	}

	// Captured date in three forms: 2026-12-29, 29 December 2026, 29 Dec 2026.
	if capStr := strings.TrimSpace(r.Captured); capStr != "" {
		addText(capStr)
		datePart := capStr
		if len(datePart) >= 10 {
			datePart = datePart[:10]
		}
		if t, err := time.Parse("2006-01-02", datePart); err == nil {
			addText(t.Format("2006-01-02"))
			addText(t.Format("2 January 2006"))
			addText(t.Format("2 Jan 2006"))
		}
	}

	// Also add formatted assistant display names if CSV keys were passed.
	if formatted, err := FormatAssistants(r.Assistants); err == nil {
		addText(formatted)
	}

	return words, numbers, rivalsExact
}

func splitWords(s string) []string {
	var out []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			w := cleanWord(cur.String())
			if w != "" {
				out = append(out, w)
			}
			cur.Reset()
		}
	}
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '\'' || r == '&' {
			cur.WriteRune(unicode.ToLower(r))
		} else {
			flush()
		}
	}
	flush()
	return out
}

func cleanWord(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.Trim(s, ".,;:!?\"'()-")
	s = strings.TrimSuffix(s, "'s")
	return s
}

func normalizeNumber(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "₹")
	s = strings.TrimSpace(s)
	s = strings.TrimSuffix(s, "%")
	s = strings.ReplaceAll(s, ",", "")
	return s
}
