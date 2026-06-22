package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/lowerkey/cmc/internal/agent"
)

type StatusEvent struct {
	Progress agent.Progress
	Done     bool
	Err      error
}

type tickMsg time.Time

func doTick() tea.Cmd {
	return tea.Tick(80*time.Millisecond, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func awaitEvent(ch <-chan StatusEvent) tea.Cmd {
	return func() tea.Msg { return <-ch }
}

type fileState struct {
	phase   string
	tool    string
	preview string
	edits   int
}

type statusUI struct {
	spinner   spinner.Model
	ch        <-chan StatusEvent
	files     map[string]*fileState // keyed by path
	fileOrder []string              // insertion order for stable rendering
	fileTotal int
	startTime time.Time
	done      bool
}

func (m statusUI) Init() tea.Cmd {
	return tea.Batch(m.spinner.Tick, doTick(), awaitEvent(m.ch))
}

func (m statusUI) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd
	case tickMsg:
		return m, doTick()
	case StatusEvent:
		if msg.Done || msg.Err != nil {
			m.done = true
			return m, tea.Quit
		}
		p := msg.Progress
		if p.FileTotal > 0 {
			m.fileTotal = p.FileTotal
		}
		if p.File != "" {
			if _, exists := m.files[p.File]; !exists {
				m.files[p.File] = &fileState{}
				m.fileOrder = append(m.fileOrder, p.File)
			}
			fs := m.files[p.File]
			if p.Phase != "" {
				fs.phase = p.Phase
				fs.tool = ""
				fs.preview = ""
			}
			if p.Tool != "" {
				fs.tool = p.Tool
				fs.preview = p.Preview
			}
			fs.edits = p.Edits
		}
		return m, awaitEvent(m.ch)
	}
	return m, nil
}

func (m statusUI) View() string {
	if m.done {
		return ""
	}

	elapsed := time.Since(m.startTime)
	elapsedStr := StyleDim.Render(fmt.Sprintf("%d:%02d", int(elapsed.Seconds())/60, int(elapsed.Seconds())%60))

	var lines []string

	if len(m.files) <= 1 {
		// Single-file view.
		var path string
		var fs *fileState
		if len(m.fileOrder) > 0 {
			path = m.fileOrder[0]
			fs = m.files[path]
		}
		line1 := fmt.Sprintf("%s  %s  %s  %s",
			m.spinner.View(),
			StyleFile.Render(filepath.Base(path)),
			StyleDim.Render("·"),
			elapsedStr,
		)
		lines = append(lines, line1)
		if fs != nil {
			lines = append(lines, fileStatusLine(fs))
		}
	} else {
		// Multi-file view: header + one row per file.
		header := fmt.Sprintf("%s  %s  %s  %s",
			m.spinner.View(),
			StyleFile.Render(fmt.Sprintf("%d files", m.fileTotal)),
			StyleDim.Render("·"),
			elapsedStr,
		)
		lines = append(lines, header)
		for _, path := range m.fileOrder {
			fs := m.files[path]
			editsStr := ""
			if fs.edits > 0 {
				editsStr = "  " + StyleOK.Render(fmt.Sprintf("%d ✓", fs.edits))
			}
			row := fmt.Sprintf("   %s  %s%s",
				StyleFile.Render(filepath.Base(path)),
				StylePhase.Render(fs.phase),
				editsStr,
			)
			lines = append(lines, row)
		}
	}

	return strings.Join(lines, "\n") + "\n"
}

func fileStatusLine(fs *fileState) string {
	parts := []string{}
	if fs.phase != "" {
		parts = append(parts, StylePhase.Render(fs.phase))
	}
	if fs.edits > 0 {
		noun := "edit"
		if fs.edits != 1 {
			noun = "edits"
		}
		parts = append(parts, StyleOK.Render(fmt.Sprintf("%d %s", fs.edits, noun)))
	}
	line2 := "   " + strings.Join(parts, StyleDim.Render("  ·  "))

	if fs.tool != "" {
		action := toolLabel(fs.tool)
		preview := ""
		if fs.preview != "" {
			preview = StyleDim.Render("  " + clamp(fs.preview, 52))
		}
		return line2 + "\n   " + StyleDim.Render(action) + preview
	}
	return line2
}

func toolLabel(tool string) string {
	switch tool {
	case "edit_file":
		return "editing"
	case "read_file":
		return "reading"
	case "write_file":
		return "rewriting"
	case "list_files":
		return "exploring"
	default:
		return tool
	}
}

func clamp(s string, n int) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	s = strings.TrimSpace(s)
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n-1]) + "…"
}

func NewStatusProgram() (*tea.Program, func(StatusEvent)) {
	ch := make(chan StatusEvent, 64)

	s := spinner.New()
	s.Spinner = spinner.Dot
	s.Style = lipgloss.NewStyle().Foreground(lipgloss.Color("214"))

	m := statusUI{
		spinner:   s,
		ch:        ch,
		files:     make(map[string]*fileState),
		startTime: time.Now(),
	}
	p := tea.NewProgram(m, tea.WithOutput(os.Stderr))

	return p, func(e StatusEvent) { ch <- e }
}
