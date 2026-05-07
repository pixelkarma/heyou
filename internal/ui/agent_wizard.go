package ui

import (
	"errors"
	"strings"

	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

var ErrAborted = errors.New("aborted")

type AgentFormData struct {
	Name         string
	Provider     string
	Model        string
	APIKey       string
	SystemPrompt string
	HelperModel  string
	BaseURL      string
}

type formField struct {
	Label       string
	Value       string
	Placeholder string
	Secret      bool
}

type formModel struct {
	title    string
	fields   []formField
	inputs   []textinput.Model
	index    int
	done     bool
	canceled bool
}

func RunAgentForm(title string, initial AgentFormData) (AgentFormData, error) {
	fields := []formField{
		{Label: "What's the name?", Value: initial.Name, Placeholder: "openai"},
		{Label: "What's the provider?", Value: defaultString(initial.Provider, "openai"), Placeholder: "openai"},
		{Label: "What's the model?", Value: initial.Model, Placeholder: "gpt-4.1-mini"},
		{Label: "What's the API key?", Value: initial.APIKey, Placeholder: "sk-...", Secret: true},
		{Label: "System prompt (optional)", Value: initial.SystemPrompt, Placeholder: "You are a careful shell agent"},
		{Label: "Helper model (optional)", Value: initial.HelperModel, Placeholder: "gpt-4.1-mini"},
		{Label: "Base URL (optional)", Value: initial.BaseURL, Placeholder: "http://localhost:11434/api"},
	}

	inputs := make([]textinput.Model, len(fields))
	for i, field := range fields {
		ti := textinput.New()
		ti.Prompt = "> "
		ti.Placeholder = field.Placeholder
		ti.SetValue(field.Value)
		ti.CharLimit = 0
		ti.Width = 72
		if field.Secret {
			ti.EchoMode = textinput.EchoPassword
			ti.EchoCharacter = '*'
		}
		if i == 0 {
			ti.Focus()
		}
		inputs[i] = ti
	}

	m := formModel{
		title:  title,
		fields: fields,
		inputs: inputs,
		index:  0,
	}
	p := tea.NewProgram(m, tea.WithAltScreen())
	result, err := p.Run()
	if err != nil {
		return AgentFormData{}, err
	}
	done, ok := result.(formModel)
	if !ok || done.canceled || !done.done {
		return AgentFormData{}, ErrAborted
	}
	return done.data(), nil
}

func (m formModel) Init() tea.Cmd { return textinput.Blink }

func (m formModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		for i := range m.inputs {
			m.inputs[i].Width = max(20, msg.Width-8)
		}
		return m, nil
	case tea.KeyMsg:
		switch msg.Type {
		case tea.KeyCtrlC:
			m.canceled = true
			return m, tea.Quit
		case tea.KeyEnter:
			if m.index < len(m.inputs)-1 {
				m.inputs[m.index].Blur()
				m.index++
				m.inputs[m.index].Focus()
				return m, nil
			}
			m.done = true
			return m, tea.Quit
		case tea.KeyShiftTab:
			if m.index > 0 {
				m.inputs[m.index].Blur()
				m.index--
				m.inputs[m.index].Focus()
			}
			return m, nil
		case tea.KeyTab:
			if m.index < len(m.inputs)-1 {
				m.inputs[m.index].Blur()
				m.index++
				m.inputs[m.index].Focus()
			}
			return m, nil
		}
	}

	var cmd tea.Cmd
	m.inputs[m.index], cmd = m.inputs[m.index].Update(msg)
	return m, cmd
}

func (m formModel) View() string {
	lines := []string{
		lipgloss.NewStyle().Foreground(lipgloss.Color("39")).Bold(true).Render(m.title),
		"",
	}
	for i, field := range m.fields {
		lines = append(lines, field.Label)
		lines = append(lines, m.inputs[i].View())
		lines = append(lines, "")
	}
	return lipgloss.NewStyle().Padding(1, 2).Render(strings.Join(lines, "\n"))
}

func (m formModel) data() AgentFormData {
	return AgentFormData{
		Name:         strings.TrimSpace(m.inputs[0].Value()),
		Provider:     strings.TrimSpace(m.inputs[1].Value()),
		Model:        strings.TrimSpace(m.inputs[2].Value()),
		APIKey:       strings.TrimSpace(m.inputs[3].Value()),
		SystemPrompt: strings.TrimSpace(m.inputs[4].Value()),
		HelperModel:  strings.TrimSpace(m.inputs[5].Value()),
		BaseURL:      strings.TrimSpace(m.inputs[6].Value()),
	}
}

type agentItem string

func (i agentItem) Title() string       { return string(i) }
func (i agentItem) Description() string { return "" }
func (i agentItem) FilterValue() string { return string(i) }

type selectModel struct {
	list     list.Model
	selected string
	done     bool
	canceled bool
}

func RunAgentSelect(title string, names []string) (string, error) {
	if len(names) == 0 {
		return "", errors.New("no agents configured")
	}
	items := make([]list.Item, 0, len(names))
	for _, name := range names {
		items = append(items, agentItem(name))
	}
	l := list.New(items, list.NewDefaultDelegate(), 40, 14)
	l.Title = title
	l.SetShowStatusBar(false)
	l.SetFilteringEnabled(false)
	l.DisableQuitKeybindings()

	p := tea.NewProgram(selectModel{list: l}, tea.WithAltScreen())
	result, err := p.Run()
	if err != nil {
		return "", err
	}
	done, ok := result.(selectModel)
	if !ok || done.canceled || !done.done {
		return "", ErrAborted
	}
	return done.selected, nil
}

func (m selectModel) Init() tea.Cmd { return nil }

func (m selectModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.Type {
		case tea.KeyCtrlC:
			m.canceled = true
			return m, tea.Quit
		case tea.KeyEnter:
			if item, ok := m.list.SelectedItem().(agentItem); ok {
				m.selected = string(item)
				m.done = true
				return m, tea.Quit
			}
		}
	}
	var cmd tea.Cmd
	m.list, cmd = m.list.Update(msg)
	return m, cmd
}

func (m selectModel) View() string { return m.list.View() }

func defaultString(value string, defaultValue string) string {
	if strings.TrimSpace(value) == "" {
		return defaultValue
	}
	return value
}
