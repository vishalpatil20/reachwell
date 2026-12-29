package review

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/vishalpatil20/reachwell/internal/config"
	"github.com/vishalpatil20/reachwell/internal/draft"
	"github.com/vishalpatil20/reachwell/internal/store"
)

type editorFinishedMsg struct {
	path string
	err  error
}

// Result summarizes the actions taken during a review session.
type Result struct {
	Approved int
	Skipped  int
	Edited   int
}

// Model is the Bubbletea model for the interactive review screen.
// This package intentionally never imports internal/send.
type Model struct {
	store           *store.Store
	dataDir         string
	unsubscribeAddr string
	items           []store.ReviewItem
	index           int
	statusMsg       string
	result          Result
}

// NewModel creates a review model for the given queue of drafted prospects.
func NewModel(st *store.Store, dataDir, unsubscribeAddr string, items []store.ReviewItem) Model {
	return Model{
		store:           st,
		dataDir:         ensureDir(dataDir),
		unsubscribeAddr: unsubscribeAddr,
		items:           items,
		index:           0,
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
		if err := draft.ValidateDraft(cur.Draft.Subject, newBody, cur.Business.Name, cur.Evidence.Seen, cur.Evidence.PageURL, m.unsubscribeAddr); err != nil {
			m.statusMsg = err.Error()
			return m, nil
		}
		updated, err := m.store.SaveEditedDraft(cur.Draft, cur.Draft.Subject, newBody)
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

		case "s":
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

		case "k":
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

		case "e":
			tmpPath, err := WriteDraftTempFile(m.dataDir, cur.Prospect.ID, cur.Draft.Body)
			if err != nil {
				m.statusMsg = fmt.Sprintf("open editor: %v", err)
				return m, nil
			}
			cmd := BuildEditorCmd(tmpPath)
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

	assistants, err := draft.FormatAssistants(cur.Evidence.Assistants)
	if err != nil {
		assistants = cur.Evidence.Assistants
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

	fmt.Fprintf(&b, "\nDraft (rev %d)\n", cur.Draft.Revision)
	fmt.Fprintf(&b, "  Subject: %s\n\n", cur.Draft.Subject)
	for _, line := range strings.Split(cur.Draft.Body, "\n") {
		if line == "" {
			b.WriteString("\n")
		} else {
			fmt.Fprintf(&b, "  %s\n", line)
		}
	}

	if m.statusMsg != "" {
		fmt.Fprintf(&b, "\n%s\n", m.statusMsg)
	}
	fmt.Fprintf(&b, "\n[s] send   [e] edit   [k] skip   [q] quit\n")
	return b.String()
}
