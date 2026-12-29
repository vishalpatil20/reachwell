package write

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/template"
)

// DefaultTemplate is verbatim identical to templates/first-touch.txt.
const DefaultTemplate = `Subject: {{.BusinessName}} and "{{.Query}}"

Hi,

I asked {{.Assistants}} for the best {{.Category}} in {{.Area}} this week. {{.Rivals}} came up. {{.BusinessName}} did not.

The reason is on your site: {{.PageURL}}. {{.Why}}

That is fixable, and it is the whole job I do. I help local businesses show up when someone asks an assistant instead of scrolling a map. If it is useful I will send you the screenshots and the two things I would change. No charge and no call.

{{.FromName}}
`

// UnsubscribeLine is the exact opt-out line required on every draft.
const UnsubscribeLine = `If you would rather not hear from me, reply "stop" and I will not write again.`

// WriteDefaultTemplate writes DefaultTemplate to path if it does not already exist.
func WriteDefaultTemplate(path string) error {
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(DefaultTemplate), 0o644)
}

// LoadTemplate reads the template from path (falling back to DefaultTemplate if
// path is empty) and validates that its first line starts with "Subject: ".
func LoadTemplate(path string) (*template.Template, error) {
	raw := DefaultTemplate
	if path != "" {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read template %s: %w", path, err)
		}
		raw = string(b)
	}
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	firstLine, _, _ := strings.Cut(raw, "\n")
	if !strings.HasPrefix(firstLine, "Subject: ") {
		return nil, fmt.Errorf("template first line must start with 'Subject: '")
	}
	tmpl, err := template.New("first-touch").Option("missingkey=error").Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("parse template: %w", err)
	}
	return tmpl, nil
}
