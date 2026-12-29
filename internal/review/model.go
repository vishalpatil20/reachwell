package review

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/vishalpatil20/reachwell/internal/config"
	"github.com/vishalpatil20/reachwell/internal/store"
	"github.com/vishalpatil20/reachwell/internal/write"
)

type editorFinishedMsg struct {
	path string
	err  error
}

// RegenerateFunc regenerates a draft for one prospect and returns the saved revision.
type RegenerateFunc func(item store.ReviewItem) (*store.Draft, error)

// Result summarizes the actions taken during a review session.
type Result struct {
	Approved    int
	Skipped     int
	Edited      int
	Regenerated int
}

// Model is the Bubbletea model for the interactive review screen.
// This package intentionally never imports internal/send.
type Model struct {
	store      *store.Store
	cfg        *config.Config
	items      []store.ReviewItem
	index      int
	statusMsg  string
	result     Result
	regenerate RegenerateFunc
}

// NewModel creates a review model for the given queue of drafted prospects.
func NewModel(st *store.Store, cfg *config.Config, items []store.ReviewItem, regen RegenerateFunc) Model {
	return Model{
		store:      st,
		cfg:        cfg,
		items:      items,
		index:      0,
		regenerate: regen,
	}
}

// Result returns the summary counts after the program exits.
func (m Model) Result() Result {
	return m.result
}

func (m Model) Init() tea.Cmd {
	return nil
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.index >= len(m.items) {
		return m, tea.Quit
	}
	cur := &m.items[m.index]

	switch msg := msg.(type) {
	case editorFinishedMsg:
		if msg.err != nil {
			m.statusMsg = fmt.Sprintf("editor error: %v", msg.err)
			return m, nil
		}
		newBody, err := ReadAndRemoveTempFile(msg.path)
		if err != nil {
			m.statusMsg = fmt.Sprintf("read edited draft: %v", err)
			return m, nil
		}
		fromName := ""
		if p := m.cfg.Active(); p != nil {
			fromName = p.FromName
		}
		rec := write.BuildRecord(cur.Business, cur.Evidence, fromName, m.cfg.AgencyName(), m.cfg.AgencyContact())
		raw := "Subject: " + cur.Draft.Subject + "\n\n" + newBody
		checked, _, err := write.CheckAndNormalize(raw, rec, cur.Evidence.Seen)
		if err != nil {
			m.statusMsg = err.Error()
			return m, nil
		}
		updated, err := m.store.SaveEditedDraft(cur.Draft, checked.Subject, checked.Body, checked.Words, "pass")
		if err != nil {
			m.statusMsg = fmt.Sprintf("save revision: %v", err)
			return m, nil
		}
		cur.Draft = *updated
		m.result.Edited++
		m.statusMsg = fmt.Sprintf("saved revision %d", updated.Revision)
		return m, nil

	case tea.KeyMsg:
		switch msg.String() {
		case "q", "ctrl+c":
			return m, tea.Quit

		case "a":
			if err := m.store.DecideDraft(cur.Draft.ID, cur.Prospect.ID, "approved"); err != nil {
				m.statusMsg = fmt.Sprintf("approve failed: %v", err)
				return m, nil
			}
			m.result.Approved++
			m.statusMsg = ""
			m.index++
			if m.index >= len(m.items) {
				return m, tea.Quit
			}
			return m, nil

		case "s":
			if err := m.store.DecideDraft(cur.Draft.ID, cur.Prospect.ID, "skipped"); err != nil {
				m.statusMsg = fmt.Sprintf("skip failed: %v", err)
				return m, nil
			}
			m.result.Skipped++
			m.statusMsg = ""
			m.index++
			if m.index >= len(m.items) {
				return m, tea.Quit
			}
			return m, nil

		case "r":
			if m.regenerate == nil {
				m.statusMsg = "regenerate not available"
				return m, nil
			}
			updated, err := m.regenerate(*cur)
			if err != nil {
				m.statusMsg = err.Error()
				return m, nil
			}
			cur.Draft = *updated
			m.result.Regenerated++
			m.statusMsg = fmt.Sprintf("regenerated revision %d", updated.Revision)
			return m, nil

		case "e":
			tmpPath, err := WriteDraftTempFile(ensureDir(m.cfg.DataDir), cur.Prospect.ID, cur.Draft.Body)
			if err != nil {
				m.statusMsg = fmt.Sprintf("open editor: %v", err)
				return m, nil
			}
			cmd, err := BuildEditorCmd(tmpPath)
			if err != nil {
				m.statusMsg = err.Error()
				return m, nil
			}
			return m, tea.ExecProcess(cmd, func(err error) tea.Msg {
				return editorFinishedMsg{path: tmpPath, err: err}
			})
		}
	}

	return m, nil
}

func (m Model) View() string {
	if m.index >= len(m.items) {
		return ""
	}
	cur := m.items[m.index]

	assistants, err := write.FormatAssistants(cur.Evidence.Assistants)
	if err != nil {
		assistants = cur.Evidence.Assistants
	}

	shotCount := 0
	if cur.Evidence.AIShotPath != "" {
		shotCount++
	}
	if cur.Evidence.PageShotPath != "" {
		shotCount++
	}
	capturedDisplay := cur.Evidence.CapturedAt
	if len(capturedDisplay) >= 16 {
		capturedDisplay = strings.Replace(capturedDisplay[:16], "T", " ", 1)
	}

	var b strings.Builder
	headerLeft := fmt.Sprintf("%s review", config.DisplayName())
	headerRight := fmt.Sprintf("%d of %d", m.index+1, len(m.items))
	fmt.Fprintf(&b, "%-56s %s\n\n", headerLeft, headerRight)

	fmt.Fprintf(&b, "%-48s %s\n", cur.Business.Name, cur.Business.Area)
	fmt.Fprintf(&b, "%s   %s   %s (%s)\n\n",
		cur.Business.Category, cur.Business.WebsiteHost, cur.Contact.Email, cur.Contact.Verification)

	fmt.Fprintf(&b, "Evidence\n")
	fmt.Fprintf(&b, "  asked %s for %q\n", assistants, cur.Evidence.Query)
	if cur.Evidence.Seen {
		fmt.Fprintf(&b, "  appeared in the answer\n")
	} else {
		fmt.Fprintf(&b, "  not in the answer. These came up: %s\n", cur.Evidence.Rivals)
	}
	if cur.Evidence.PageURL != "" {
		fmt.Fprintf(&b, "  %s\n", cur.Evidence.PageURL)
	}
	if cur.Evidence.Why != "" {
		fmt.Fprintf(&b, "  %s\n", cur.Evidence.Why)
	}
	fmt.Fprintf(&b, "  captured %s, screenshots %d\n", capturedDisplay, shotCount)

	modelPart := cur.Draft.Model
	if modelPart == "" {
		modelPart = "-"
	}
	fmt.Fprintf(&b, "\nDraft  revision %d   %s   %s   grounded %s   %d words\n",
		cur.Draft.Revision, cur.Draft.Mode, modelPart, cur.Draft.Grounding, cur.Draft.Words)
	fmt.Fprintf(&b, "  Subject: %s\n\n", cur.Draft.Subject)
	for _, line := range strings.Split(cur.Draft.Body, "\n") {
		if line == "" {
			b.WriteString("\n")
		} else {
			fmt.Fprintf(&b, "  %s\n", line)
		}
	}

	fmt.Fprintf(&b, "\nClip\n")
	if cur.Clip != nil && cur.Clip.State == "rendered" && cur.Clip.MP4Path != "" {
		fmt.Fprintf(&b, "  %s   %.1fs\n", cur.Clip.MP4Path, float64(cur.Clip.DurationMS)/1000.0)
	} else {
		fmt.Fprintf(&b, "  none\n")
	}

	if m.statusMsg != "" {
		fmt.Fprintf(&b, "\n%s\n", m.statusMsg)
	}
	fmt.Fprintf(&b, "\n[a] approve   [e] edit   [r] regenerate   [s] skip   [q] quit\n")
	return b.String()
}
