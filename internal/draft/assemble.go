package draft

import (
	"bytes"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"text/template"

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

var htmlTagRe = regexp.MustCompile(`<[a-zA-Z/][^>]*>`)

// TemplateData holds the exact variables available to templates/first-touch.txt.
type TemplateData struct {
	BusinessName string
	Category     string
	Area         string
	Query        string
	Assistants   string
	Rivals       string
	PageURL      string
	Why          string
	FromName     string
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

// ValidateEvidence validates an evidence record against the prospect's websiteHost.
func ValidateEvidence(e store.Evidence, websiteHost string) error {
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

// Assemble renders the subject and body from the template, business, and evidence,
// and applies all draft validation rules.
func Assemble(tmpl *template.Template, b store.Business, e *store.Evidence, fromName, unsubscribeAddr string) (string, string, error) {
	if e == nil {
		return "", "", &config.RefusedError{Reason: "no evidence recorded for prospect; run evidence set first"}
	}
	if e.Seen {
		return "", "", &config.RefusedError{
			Reason: fmt.Sprintf("prospect %d already appears in that answer; the pitch would be false", e.ProspectID),
		}
	}
	assistants, err := FormatAssistants(e.Assistants)
	if err != nil {
		return "", "", err
	}

	data := TemplateData{
		BusinessName: strings.TrimSpace(b.Name),
		Category:     strings.TrimSpace(b.Category),
		Area:         strings.TrimSpace(b.Area),
		Query:        strings.TrimSpace(e.Query),
		Assistants:   assistants,
		Rivals:       strings.TrimSpace(e.Rivals),
		PageURL:      strings.TrimSpace(e.PageURL),
		Why:          strings.TrimSpace(e.Why),
		FromName:     strings.TrimSpace(fromName),
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", "", fmt.Errorf("render template: %w", err)
	}

	rendered := strings.ReplaceAll(buf.String(), "\r\n", "\n")
	idx := strings.Index(rendered, "\n\n")
	if idx < 0 {
		return "", "", &config.RefusedError{Reason: "template must separate Subject line and body with a blank line"}
	}
	header := rendered[:idx]
	body := wrapLongLines(strings.TrimSpace(rendered[idx+2:]), 200)

	firstLine, _, _ := strings.Cut(header, "\n")
	if !strings.HasPrefix(firstLine, "Subject: ") {
		return "", "", &config.RefusedError{Reason: "template first line must start with 'Subject: '"}
	}
	subject := strings.TrimSpace(strings.TrimPrefix(firstLine, "Subject: "))

	if err := ValidateDraft(subject, body, b.Name, e.Seen, e.PageURL, unsubscribeAddr); err != nil {
		return "", "", err
	}
	return subject, body, nil
}

func wrapLongLines(text string, maxLen int) string {
	lines := strings.Split(text, "\n")
	var out []string
	for _, line := range lines {
		if len(line) <= maxLen {
			out = append(out, line)
			continue
		}
		words := strings.Fields(line)
		var cur string
		for _, w := range words {
			if cur == "" {
				cur = w
				continue
			}
			if len(cur)+1+len(w) <= maxLen {
				cur += " " + w
			} else {
				out = append(out, cur)
				cur = w
			}
		}
		if cur != "" {
			out = append(out, cur)
		}
	}
	return strings.Join(out, "\n")
}

// ValidateDraft enforces all plain-text, length, content, and unsubscribe checks.
func ValidateDraft(subject, body, businessName string, seen bool, pageURL, unsubscribeAddr string) error {
	if strings.TrimSpace(subject) == "" {
		return &config.RefusedError{Reason: "draft subject is empty"}
	}
	if strings.TrimSpace(body) == "" {
		return &config.RefusedError{Reason: "draft body is empty"}
	}
	if len(body) > 1200 {
		return &config.RefusedError{Reason: fmt.Sprintf("draft body is %d characters, maximum is 1200", len(body))}
	}

	normBody := strings.ReplaceAll(body, "\r\n", "\n")
	for i, line := range strings.Split(normBody, "\n") {
		if len(line) > 200 {
			return &config.RefusedError{Reason: fmt.Sprintf("draft body line %d is %d characters, maximum is 200", i+1, len(line))}
		}
		if strings.HasPrefix(strings.TrimSpace(line), "<") {
			return &config.RefusedError{Reason: "draft must be plain text only (line starts with '<')"}
		}
	}
	if htmlTagRe.MatchString(subject) || htmlTagRe.MatchString(normBody) {
		return &config.RefusedError{Reason: "draft must be plain text only (HTML tags are not allowed)"}
	}

	bizName := strings.TrimSpace(businessName)
	if bizName != "" {
		if !strings.Contains(subject, bizName) {
			return &config.RefusedError{Reason: fmt.Sprintf("draft subject must contain business name %q", bizName)}
		}
		if !strings.Contains(normBody, bizName) {
			return &config.RefusedError{Reason: fmt.Sprintf("draft body must contain business name %q", bizName)}
		}
	}

	if !seen && strings.TrimSpace(pageURL) != "" {
		if !strings.Contains(normBody, strings.TrimSpace(pageURL)) {
			return &config.RefusedError{Reason: fmt.Sprintf("draft body must cite evidence page URL %q", pageURL)}
		}
	}

	lowerBody := strings.ToLower(normBody)
	if strings.Contains(lowerBody, "if you would rather not hear from me") {
		return &config.RefusedError{Reason: "unsubscribe line must not be in the draft; send appends it automatically"}
	}
	if unsub := strings.ToLower(strings.TrimSpace(unsubscribeAddr)); unsub != "" && strings.Contains(lowerBody, unsub) {
		return &config.RefusedError{Reason: "unsubscribe address must not be in the draft; send appends it automatically"}
	}
	return nil
}
