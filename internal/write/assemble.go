package write

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"text/template"
	"unicode/utf8"

	"github.com/vishalpatil20/reachwell/internal/config"
	"github.com/vishalpatil20/reachwell/internal/store"
)

var allowedAssistants = map[string]string{
	"chatgpt":             "ChatGPT",
	"perplexity":          "Perplexity",
	"gemini":              "Gemini",
	"copilot":             "Copilot",
	"google-ai-overviews": "Google AI Overviews",
}

var allowedShotExts = map[string]bool{
	".png":  true,
	".jpg":  true,
	".jpeg": true,
	".webp": true,
}

var (
	htmlTagRe       = regexp.MustCompile(`<[a-zA-Z/][^>]*>`)
	markdownEmphRe  = regexp.MustCompile(`(\*\*[^*]+\*\*|__[^_]+__)`)
	minShotBytes    = int64(20 * 1024)
)

// TemplateData holds the exact variables available to templates/first-touch.txt.
type TemplateData struct {
	BusinessName  string
	Category      string
	Area          string
	Query         string
	Assistants    string
	Rivals        string
	PageURL       string
	Why           string
	FromName      string
	AgencyName    string
	AgencyContact string
}

// FormatAssistants validates a comma-separated list of assistant keys and
// formats them as human-readable names joined with commas and "and".
func FormatAssistants(csv string) (string, error) {
	var names []string
	seen := map[string]bool{}
	for _, raw := range strings.Split(csv, ",") {
		k := strings.ToLower(strings.TrimSpace(raw))
		if k == "" {
			continue
		}
		display, ok := allowedAssistants[k]
		if !ok {
			return "", &config.RefusedError{
				Reason: fmt.Sprintf("unknown assistant %q; allowed: chatgpt, perplexity, gemini, copilot, google-ai-overviews", k),
			}
		}
		if !seen[k] {
			seen[k] = true
			names = append(names, display)
		}
	}
	if len(names) == 0 {
		return "", &config.RefusedError{Reason: "at least one assistant is required"}
	}
	if len(names) == 1 {
		return names[0], nil
	}
	if len(names) == 2 {
		return names[0] + " and " + names[1], nil
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1], nil
}

// ValidateShotPath checks that p is an existing regular file with an allowed
// image extension and at least 20 KiB, returning its absolute path.
func ValidateShotPath(p, label string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", &config.RefusedError{Reason: fmt.Sprintf("%s is required when --seen no", label)}
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", &config.RefusedError{Reason: fmt.Sprintf("invalid %s path %q: %v", label, p, err)}
	}
	ext := strings.ToLower(filepath.Ext(abs))
	if !allowedShotExts[ext] {
		return "", &config.RefusedError{
			Reason: fmt.Sprintf("unsupported screenshot extension %q for %s; use .png, .jpg, .jpeg or .webp", ext, label),
		}
	}
	fi, err := os.Stat(abs)
	if err != nil || !fi.Mode().IsRegular() {
		return "", &config.RefusedError{Reason: fmt.Sprintf("%s file does not exist or is not a regular file: %s", label, abs)}
	}
	if fi.Size() < minShotBytes {
		return "", &config.RefusedError{Reason: fmt.Sprintf("%s is %d bytes, minimum is 20 KiB: %s", label, fi.Size(), abs)}
	}
	return abs, nil
}

// ValidateEvidence validates an evidence record against the prospect's websiteHost.
func ValidateEvidence(e *store.Evidence, websiteHost string) error {
	if strings.TrimSpace(e.Query) == "" {
		return &config.RefusedError{Reason: "query is required"}
	}
	if _, err := FormatAssistants(e.Assistants); err != nil {
		return err
	}
	if !e.Seen {
		if strings.TrimSpace(e.Rivals) == "" {
			return &config.RefusedError{Reason: "--rivals is required when --seen no"}
		}
		if strings.TrimSpace(e.PageURL) == "" {
			return &config.RefusedError{Reason: "--page is required when --seen no"}
		}
		if strings.TrimSpace(e.Why) == "" {
			return &config.RefusedError{Reason: "--why is required when --seen no"}
		}
		aiAbs, err := ValidateShotPath(e.AIShotPath, "--ai-shot")
		if err != nil {
			return err
		}
		e.AIShotPath = aiAbs
		pageAbs, err := ValidateShotPath(e.PageShotPath, "--page-shot")
		if err != nil {
			return err
		}
		e.PageShotPath = pageAbs
	}
	if strings.TrimSpace(e.PageURL) != "" {
		u, err := url.Parse(strings.TrimSpace(e.PageURL))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
			return &config.RefusedError{Reason: fmt.Sprintf("invalid page URL %q", e.PageURL)}
		}
		pageHost := strings.ToLower(strings.TrimPrefix(u.Hostname(), "www."))
		bizHost := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(websiteHost), "www."))
		if bizHost != "" && pageHost != bizHost {
			return &config.RefusedError{
				Reason: fmt.Sprintf("page URL host %q does not match prospect website host %q", pageHost, bizHost),
			}
		}
	}
	if strings.TrimSpace(e.Why) != "" {
		why := strings.TrimSpace(e.Why)
		if len(why) > 300 {
			return &config.RefusedError{Reason: "why must be at most 300 characters"}
		}
		if strings.Contains(why, "{{") || strings.Contains(why, "}}") || strings.Contains(strings.ToLower(why), "template") {
			return &config.RefusedError{Reason: "why must be your own words and cannot contain '{{', '}}', or 'template'"}
		}
	}
	return nil
}

// BuildRecord constructs the grounding Record from business, evidence, and agency fields.
func BuildRecord(b store.Business, e store.Evidence, fromName, agencyName, agencyContact string) Record {
	rating := ""
	if b.Rating != nil {
		rating = strconv.FormatFloat(*b.Rating, 'f', -1, 64)
	}
	revCount := ""
	if b.ReviewCount != nil {
		revCount = strconv.Itoa(*b.ReviewCount)
	}
	captured := e.CapturedAt
	if len(captured) >= 10 {
		captured = captured[:10]
	}
	assistants, err := FormatAssistants(e.Assistants)
	if err != nil {
		assistants = e.Assistants
	}
	return Record{
		BusinessName:  strings.TrimSpace(b.Name),
		Category:      strings.TrimSpace(b.Category),
		Area:          strings.TrimSpace(b.Area),
		Address:       strings.TrimSpace(b.Address),
		WebsiteHost:   strings.TrimSpace(b.WebsiteHost),
		Rating:        rating,
		ReviewCount:   revCount,
		Query:         strings.TrimSpace(e.Query),
		Assistants:    assistants,
		Rivals:        strings.TrimSpace(e.Rivals),
		PageURL:       strings.TrimSpace(e.PageURL),
		Why:           strings.TrimSpace(e.Why),
		Captured:      captured,
		FromName:      strings.TrimSpace(fromName),
		AgencyName:    strings.TrimSpace(agencyName),
		AgencyContact: strings.TrimSpace(agencyContact),
		Unsubscribe:   UnsubscribeLine,
	}
}

// BuildUserJSON encodes the exact JSON payload sent as the user message to the LLM.
func BuildUserJSON(rec Record) (string, error) {
	var rivals []string
	for _, r := range strings.Split(rec.Rivals, ",") {
		if t := strings.TrimSpace(r); t != "" {
			rivals = append(rivals, t)
		}
	}
	if rivals == nil {
		rivals = []string{}
	}
	payload := map[string]any{
		"business": map[string]any{
			"name":         rec.BusinessName,
			"category":     rec.Category,
			"area":         rec.Area,
			"website_host": rec.WebsiteHost,
			"rating":       rec.Rating,
			"review_count": rec.ReviewCount,
		},
		"evidence": map[string]any{
			"query":      rec.Query,
			"assistants": rec.Assistants,
			"seen":       false,
			"rivals":     rivals,
			"page_url":   rec.PageURL,
			"why":        rec.Why,
			"captured":   rec.Captured,
		},
		"agency": map[string]any{
			"from_name":      rec.FromName,
			"agency_name":    rec.AgencyName,
			"agency_contact": rec.AgencyContact,
		},
		"unsubscribe_line": rec.Unsubscribe,
	}
	b, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// RenderTemplate renders the plain-text template and returns the raw Subject + body text.
func RenderTemplate(tmpl *template.Template, rec Record) (string, error) {
	data := TemplateData{
		BusinessName:  rec.BusinessName,
		Category:      rec.Category,
		Area:          rec.Area,
		Query:         rec.Query,
		Assistants:    rec.Assistants,
		Rivals:        rec.Rivals,
		PageURL:       rec.PageURL,
		Why:           rec.Why,
		FromName:      rec.FromName,
		AgencyName:    rec.AgencyName,
		AgencyContact: rec.AgencyContact,
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("render template: %w", err)
	}
	return buf.String(), nil
}

// CheckedDraft holds a validated, grounded draft ready to save.
type CheckedDraft struct {
	Subject string
	Body    string
	Words   int
}

// CheckAndNormalize parses raw ("Subject: ...\n\n<body>") and runs all 8 checks
// from section 13 in exact order, including the grounding check.
func CheckAndNormalize(raw string, rec Record, seen bool) (*CheckedDraft, Result, error) {
	norm := strings.ReplaceAll(strings.TrimSpace(raw), "\r\n", "\n")

	// 1. Shape: Subject: on first line, then one blank line, then body.
	idx := strings.Index(norm, "\n\n")
	if idx < 0 || !strings.HasPrefix(norm, "Subject: ") {
		return nil, Result{}, &config.RefusedError{Reason: "the draft does not start with a subject line"}
	}
	header := norm[:idx]
	if strings.Contains(header, "\n") {
		return nil, Result{}, &config.RefusedError{Reason: "the draft does not start with a subject line"}
	}
	subject := strings.TrimSpace(strings.TrimPrefix(header, "Subject: "))
	body := strings.TrimSpace(norm[idx+2:])

	// 2. Subject length <= 60 runes.
	subjRunes := utf8.RuneCountInString(subject)
	if subjRunes == 0 {
		return nil, Result{}, &config.RefusedError{Reason: "the draft does not start with a subject line"}
	}
	if subjRunes > 60 {
		return nil, Result{}, &config.RefusedError{
			Reason: fmt.Sprintf("the subject is %d characters, the limit is 60", subjRunes),
		}
	}

	// 3. Plain text only.
	if hasMarkup(subject) || hasMarkup(body) {
		return nil, Result{}, &config.RefusedError{Reason: "the draft contains markup"}
	}

	// 4. Unsubscribe line: exact match on its own line; append once if absent; refuse if altered.
	unsub := rec.Unsubscribe
	if unsub == "" {
		unsub = UnsubscribeLine
	}
	bodyWithoutClip, clipBlock := splitClipBlock(body)
	bodyCore, err := normalizeUnsubscribe(bodyWithoutClip, unsub)
	if err != nil {
		return nil, Result{}, err
	}

	// 5. Word count < 120 words (excluding unsubscribe line and clip block).
	words := len(strings.Fields(bodyCore))
	if words >= 120 {
		return nil, Result{}, &config.RefusedError{
			Reason: fmt.Sprintf("the body is %d words, the limit is 120", words),
		}
	}

	// 6. Business name in subject and body.
	if rec.BusinessName != "" {
		if !strings.Contains(subject, rec.BusinessName) {
			return nil, Result{}, &config.RefusedError{Reason: "the business name is missing from the subject"}
		}
		if !strings.Contains(bodyCore, rec.BusinessName) {
			return nil, Result{}, &config.RefusedError{Reason: "the business name is missing from the body"}
		}
	}

	// 7. Page URL in body when seen == false.
	if !seen && rec.PageURL != "" && !strings.Contains(bodyCore, rec.PageURL) {
		return nil, Result{}, &config.RefusedError{
			Reason: fmt.Sprintf("the page URL %s is missing from the body", rec.PageURL),
		}
	}

	// 8. Grounding check on subject + model body (before clip block).
	gRes := Ground(subject, bodyCore, rec)
	if !gRes.OK {
		return nil, gRes, formatGroundingRefusal(gRes)
	}

	finalBody := strings.TrimSpace(bodyCore) + "\n\n" + unsub
	if clipBlock != "" {
		finalBody += "\n\n" + clipBlock
	}

	return &CheckedDraft{
		Subject: subject,
		Body:    finalBody,
		Words:   words,
	}, gRes, nil
}

// AppendClipBlock appends the two-line URL clip block after the unsubscribe line.
func AppendClipBlock(body, gifURL, mp4URL string) string {
	core, _ := splitClipBlock(body)
	if strings.TrimSpace(gifURL) == "" || strings.TrimSpace(mp4URL) == "" {
		return core
	}
	return strings.TrimRight(core, "\n") + "\n\nClip: " + strings.TrimSpace(gifURL) +
		"\nWatch the 25 second clip: " + strings.TrimSpace(mp4URL)
}

func splitClipBlock(body string) (string, string) {
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		if strings.HasPrefix(strings.TrimSpace(lines[i]), "Clip: http") {
			before := strings.TrimSpace(strings.Join(lines[:i], "\n"))
			block := strings.TrimSpace(strings.Join(lines[i:], "\n"))
			return before, block
		}
	}
	return strings.TrimSpace(body), ""
}

func normalizeUnsubscribe(body, exact string) (string, error) {
	lines := strings.Split(body, "\n")
	exactCount := 0
	var kept []string
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if trim == exact {
			exactCount++
			continue
		}
		lower := strings.ToLower(trim)
		if strings.Contains(lower, "would rather not hear") ||
			(strings.Contains(lower, "reply") && strings.Contains(lower, "stop") && strings.Contains(lower, "write again")) {
			return "", &config.RefusedError{Reason: "the unsubscribe line was altered; it must appear verbatim"}
		}
		kept = append(kept, line)
	}
	if exactCount > 1 {
		return "", &config.RefusedError{Reason: "the unsubscribe line appears more than once"}
	}
	return strings.TrimSpace(strings.Join(kept, "\n")), nil
}

func hasMarkup(s string) bool {
	if strings.Contains(s, "```") {
		return true
	}
	if htmlTagRe.MatchString(s) || markdownEmphRe.MatchString(s) {
		return true
	}
	for _, line := range strings.Split(s, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "<") {
			return true
		}
	}
	return false
}

func formatGroundingRefusal(res Result) error {
	var b strings.Builder
	fmt.Fprintf(&b, "the draft contains %d tokens the evidence does not support\n", len(res.Tokens))
	for _, tok := range res.Tokens {
		fmt.Fprintf(&b, "  %-16s %-8s not in the evidence or the business record\n", tok.Text, tok.Kind)
	}
	b.WriteString("The model may be fluent; it may not invent. Nothing was saved.")
	return &config.RefusedError{Reason: b.String()}
}
