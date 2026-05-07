package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/admin/heyou/internal/session"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

var (
	titleStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("39")).Bold(true)
	promptStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("205"))
	errorStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("196"))
)

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

type chatSubmitted struct {
	lines []string
	err   error
}

type model struct {
	session  *session.State
	submit   func(string) ([]string, error)
	input    textarea.Model
	viewport viewport.Model
	lines    []string
	width    int
	height   int
	running  bool
	spin     int
}

func RunChat(state *session.State, submit func(string) ([]string, error)) error {
	ta := textarea.New()
	ta.Placeholder = "ctrl-d to send"
	ta.Focus()
	ta.Prompt = "> "
	ta.CharLimit = 0
	ta.SetWidth(72)
	ta.SetHeight(5)
	ta.ShowLineNumbers = false
	ta.KeyMap.InsertNewline.SetKeys("enter")

	vp := viewport.New(72, 12)
	vp.SetContent(" ")

	m := model{
		session:  state,
		submit:   submit,
		input:    ta,
		viewport: vp,
		lines: []string{
			titleStyle.Render(fmt.Sprintf("Agent %q in %s mode", fallback(state.CurrentAgent, "none"), fallback(state.LastMode, "print"))),
		},
	}

	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion())
	_, err := p.Run()
	return err
}

func (m model) Init() tea.Cmd {
	return tea.Batch(textarea.Blink, spinnerTick())
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.input.SetWidth(max(20, msg.Width-4))
		m.input.SetHeight(5)
		m.viewport.Width = max(20, msg.Width-4)
		m.viewport.Height = max(1, msg.Height-9)
		m.syncViewport()
		return m, nil
	case tea.KeyMsg:
		switch msg.Type {
		case tea.KeyCtrlC:
			return m, tea.Quit
		case tea.KeyEsc:
			m.input.Reset()
			return m, nil
		case tea.KeyCtrlD:
			if m.running || strings.TrimSpace(m.input.Value()) == "" {
				return m, nil
			}
			text := strings.TrimSpace(m.input.Value())
			m.lines = append(m.lines, promptStyle.Render("> "+text))
			m.syncViewport()
			m.input.Reset()
			m.running = true
			return m, tea.Batch(spinnerTick(), func() tea.Msg {
				lines, err := m.submit(text)
				return chatSubmitted{lines: lines, err: err}
			})
		case tea.KeyPgUp:
			m.viewport.HalfPageUp()
			return m, nil
		case tea.KeyPgDown:
			m.viewport.HalfPageDown()
			return m, nil
		}
	case tea.MouseMsg:
		switch msg.Button {
		case tea.MouseButtonWheelUp:
			m.viewport.LineUp(3)
			return m, nil
		case tea.MouseButtonWheelDown:
			m.viewport.LineDown(3)
			return m, nil
		}
	case chatSubmitted:
		m.running = false
		if msg.err != nil {
			m.lines = append(m.lines, errorStyle.Render("error: "+msg.err.Error()))
			m.syncViewport()
			return m, nil
		}
		m.lines = append(m.lines, msg.lines...)
		m.syncViewport()
		return m, nil
	case spinnerMsg:
		if !m.running {
			return m, nil
		}
		m.spin = (m.spin + 1) % len(spinnerFrames)
		return m, spinnerTick()
	}

	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m model) View() string {
	spinnerLine := ""
	if m.running {
		spinnerLine = spinnerFrames[m.spin]
	}
	return lipgloss.NewStyle().Padding(1, 2).Render(
		strings.Join([]string{
			m.viewport.View(),
			"",
			spinnerLine,
			"",
			m.input.View(),
		}, "\n"),
	)
}

func (m *model) syncViewport() {
	content := strings.Join(m.wrapLines(), "\n\n")
	if content == "" {
		content = " "
	}
	m.viewport.SetContent(content)
	m.viewport.GotoBottom()
}

func (m *model) wrapLines() []string {
	if m.viewport.Width <= 0 {
		return m.lines
	}
	wrapped := make([]string, 0, len(m.lines))
	style := lipgloss.NewStyle().Width(m.viewport.Width)
	for _, line := range m.lines {
		wrapped = append(wrapped, style.Render(line))
	}
	return wrapped
}

func max(a int, b int) int {
	if a > b {
		return a
	}
	return b
}

func fallback(value string, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

type spinnerMsg struct{}

func spinnerTick() tea.Cmd {
	return tea.Tick(120*time.Millisecond, func(time.Time) tea.Msg {
		return spinnerMsg{}
	})
}
