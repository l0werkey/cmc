package tui

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/lowerkey/cmc/internal/provider"
	"golang.org/x/term"
)

var (
	StyleTime    = lipgloss.NewStyle().Foreground(lipgloss.Color("243"))
	StyleFile    = lipgloss.NewStyle().Foreground(lipgloss.Color("39")).Bold(true)
	StylePhase   = lipgloss.NewStyle().Foreground(lipgloss.Color("214"))
	StyleOK      = lipgloss.NewStyle().Foreground(lipgloss.Color("82"))
	StyleFail    = lipgloss.NewStyle().Foreground(lipgloss.Color("196"))
	StyleWarn    = lipgloss.NewStyle().Foreground(lipgloss.Color("220"))
	StyleInfo    = lipgloss.NewStyle().Foreground(lipgloss.Color("243"))
	StyleDim     = lipgloss.NewStyle().Foreground(lipgloss.Color("240"))
	StyleProvider = lipgloss.NewStyle().Foreground(lipgloss.Color("135"))
)

func IsTTY() bool {
	return term.IsTerminal(int(os.Stderr.Fd()))
}

type Logger struct {
	w io.Writer
}

func NewLogger() *Logger {
	return &Logger{w: os.Stderr}
}

func (l *Logger) ts() string {
	return StyleTime.Render(time.Now().Format("15:04:05"))
}

func (l *Logger) Info(msg string) {
	fmt.Fprintf(l.w, "  %s  %s\n", l.ts(), StyleInfo.Render(msg))
}

func (l *Logger) Warn(msg string) {
	fmt.Fprintf(l.w, "  %s  %s %s\n", l.ts(), StyleWarn.Render("!"), msg)
}

func (l *Logger) FilePhase(file, phase string) {
	fmt.Fprintf(l.w, "  %s  %s  %s\n", l.ts(), StyleFile.Render(file), StylePhase.Render(phase))
}

func (l *Logger) OK(msg string) {
	fmt.Fprintf(l.w, "  %s  %s  %s\n", l.ts(), StyleOK.Render("✓"), msg)
}

func (l *Logger) Fail(msg string) {
	fmt.Fprintf(l.w, "  %s  %s  %s\n", l.ts(), StyleFail.Render("✗"), msg)
}

func Confirm(question string) bool {
	if !IsTTY() {
		return false
	}
	sep := StyleDim.Render(strings.Repeat("─", 56))
	hint := StyleDim.Render("Y/n")
	fmt.Fprintf(os.Stderr, "  %s\n\n  %s  %s  ", sep, StylePhase.Render(question), hint)
	scanner := bufio.NewScanner(os.Stdin)
	if scanner.Scan() {
		ans := strings.TrimSpace(strings.ToLower(scanner.Text()))
		return ans == "" || ans == "y" || ans == "yes"
	}
	return false
}

type modelItem struct {
	m provider.ModelInfo
}

func (i modelItem) Title() string {
	label := i.m.DisplayName
	if i.m.ProviderName != "" {
		label = StyleProvider.Render("["+i.m.ProviderName+"]") + " " + label
	}
	return label
}
func (i modelItem) Description() string { return i.m.ID }
func (i modelItem) FilterValue() string {
	return i.m.ProviderName + " " + i.m.ID + " " + i.m.DisplayName
}

type pickerModel struct {
	list     list.Model
	selected *provider.ModelInfo
	quitting bool
}

func (m pickerModel) Init() tea.Cmd {
	return func() tea.Msg {
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}}
	}
}

func (m pickerModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "enter":
			item, ok := m.list.SelectedItem().(modelItem)
			if ok {
				m.selected = &item.m
				m.quitting = true
				return m, tea.Quit
			}
		case "ctrl+c":
			m.quitting = true
			return m, tea.Quit
		}
	case tea.WindowSizeMsg:
		m.list.SetWidth(msg.Width)
	}
	var cmd tea.Cmd
	m.list, cmd = m.list.Update(msg)
	return m, cmd
}

func (m pickerModel) View() string {
	if m.quitting {
		return ""
	}
	return "\n" + m.list.View() + "\n  (type to search · enter to select · ctrl+c to quit)\n"
}

func PickModel(models []provider.ModelInfo) (provider.ModelInfo, error) {
	if len(models) == 0 {
		return provider.ModelInfo{}, fmt.Errorf("no models available from any configured provider")
	}
	if !IsTTY() {
		return models[0], nil
	}

	items := make([]list.Item, len(models))
	for i, m := range models {
		items[i] = modelItem{m}
	}

	l := list.New(items, list.NewDefaultDelegate(), 70, min(len(models)+4, 24))
	l.Title = "Select model"
	l.SetShowStatusBar(false)
	l.SetFilteringEnabled(true)
	l.Styles.Title = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("39"))

	pm := pickerModel{list: l}
	p := tea.NewProgram(pm, tea.WithOutput(os.Stderr))
	result, err := p.Run()
	if err != nil {
		return provider.ModelInfo{}, err
	}

	final := result.(pickerModel)
	if final.selected == nil {
		return provider.ModelInfo{}, fmt.Errorf("no model selected")
	}
	return *final.selected, nil
}

func PrintDiff(path, unifiedDiff string) {
	sep := StyleDim.Render(strings.Repeat("─", 56))
	fmt.Printf("\n  %s  %s\n\n", StyleFile.Render(path), sep)
	for _, line := range strings.Split(unifiedDiff, "\n") {
		switch {
		case strings.HasPrefix(line, "+++") || strings.HasPrefix(line, "---"):
			// skip --- a/file +++ b/file headers, they repeat the filename
		case strings.HasPrefix(line, "@@"):
			fmt.Printf("  %s\n", StyleDim.Render(line))
		case strings.HasPrefix(line, "+"):
			fmt.Printf("  %s\n", StyleOK.Render(line))
		case strings.HasPrefix(line, "-"):
			fmt.Printf("  %s\n", StyleFail.Render(line))
		default:
			fmt.Printf("  %s\n", line)
		}
	}
	fmt.Println()
}
