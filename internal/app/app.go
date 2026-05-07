package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/admin/heyou/internal/agent"
	"github.com/admin/heyou/internal/config"
	"github.com/admin/heyou/internal/provider"
	"github.com/admin/heyou/internal/runtime"
	"github.com/admin/heyou/internal/session"
	"github.com/admin/heyou/internal/ui"
	"golang.org/x/term"
)

func Run(args []string) error {
	args = normalizeLongFlags(args)
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	if len(args) == 0 {
		if len(cfg.Agents) == 0 {
			return errors.New(`no agents configured; run: heyou agent new`)
		}
		state, err := session.LoadOrCreate(cfg.DefaultAgent)
		if err != nil {
			return err
		}
		return ui.RunChat(state, func(prompt string) ([]string, error) {
			return runPromptInteractive(cfg, state, prompt)
		})
	}

	modeFS := flag.NewFlagSet("heyou", flag.ContinueOnError)
	modeFS.SetOutput(io.Discard)
	modeFlag := modeFS.String("mode", "", "Execution mode for this terminal session: print, auto, full")
	if err := modeFS.Parse(args); err != nil {
		return err
	}
	remaining := modeFS.Args()
	if len(remaining) == 0 {
		if len(cfg.Agents) == 0 {
			return errors.New(`no agents configured; run: heyou agent new`)
		}
		state, err := session.LoadOrCreate(cfg.DefaultAgent)
		if err != nil {
			return err
		}
		if strings.TrimSpace(*modeFlag) != "" {
			mode, err := runtime.ParseMode(*modeFlag)
			if err != nil {
				return err
			}
			state.LastMode = string(mode)
			if err := session.Save(state); err != nil {
				return err
			}
		}
		return ui.RunChat(state, func(prompt string) ([]string, error) {
			return runPromptInteractive(cfg, state, prompt)
		})
	}

	switch remaining[0] {
	case "help", "-h", "--help":
		printUsage(os.Stdout)
		return nil
	case "agents":
		return runAgents(os.Stdout, cfg)
	case "agent":
		return runAgent(os.Stdout, cfg, remaining[1:])
	case "mode":
		if len(cfg.Agents) == 0 {
			return errors.New(`no agents configured; run: heyou agent new`)
		}
		return runMode(os.Stdout, cfg, remaining[1:])
	default:
		if strings.HasPrefix(remaining[0], "-") {
			return fmt.Errorf("unknown command %q", remaining[0])
		}
		if len(cfg.Agents) == 0 {
			return errors.New(`no agents configured; run: heyou agent new`)
		}
		return runPrompt(os.Stdout, cfg, strings.Join(remaining, " "), *modeFlag)
	}
}

func runAgents(w io.Writer, cfg *config.Config) error {
	if len(cfg.Agents) == 0 {
		_, err := fmt.Fprintln(w, "No agents configured.")
		return err
	}
	for _, def := range cfg.Agents {
		line := fmt.Sprintf("%s\tprovider=%s\tmodel=%s", def.Name, def.Provider, def.Model)
		if cfg.DefaultAgent == def.Name {
			line += "\t(default)"
		}
		if _, err := fmt.Fprintln(w, line); err != nil {
			return err
		}
	}
	return nil
}

func runAgent(w io.Writer, cfg *config.Config, args []string) error {
	if len(args) == 0 {
		printAgentUsage(w)
		return nil
	}

	switch args[0] {
	case "new":
		return runAgentNew(w, cfg, args[1:])
	case "edit":
		return runAgentEdit(w, cfg, args[1:])
	case "use":
		return runAgentUse(w, cfg, args[1:])
	case "current":
		return runAgentCurrent(w, cfg)
	case "default":
		return runAgentDefault(w, cfg, args[1:])
	case "delete":
		return runAgentDelete(w, cfg, args[1:])
	default:
		return fmt.Errorf("unknown agent subcommand %q", args[0])
	}
}

func runAgentNew(w io.Writer, cfg *config.Config, args []string) error {
	fs := flag.NewFlagSet("heyou agent new", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	provider := fs.String("provider", agent.DefaultProvider, "Provider: openai, claude, ollama")
	model := fs.String("model", "", "Primary model identifier")
	apiKey := fs.String("api-key", "", "Provider API key")
	systemPrompt := fs.String("system-prompt", "", "System prompt override")
	helperModel := fs.String("helper-model", "", "Optional helper model for subagent work")
	baseURL := fs.String("base-url", "", "Optional base URL for local or custom provider endpoints")

	if err := fs.Parse(args); err != nil {
		return err
	}
	rest := fs.Args()

	if len(rest) != 1 || strings.TrimSpace(*model) == "" {
		form, err := ui.RunAgentForm("New Agent", ui.AgentFormData{
			Name:         firstOrEmpty(rest),
			Provider:     strings.TrimSpace(*provider),
			Model:        strings.TrimSpace(*model),
			APIKey:       strings.TrimSpace(*apiKey),
			SystemPrompt: strings.TrimSpace(*systemPrompt),
			HelperModel:  strings.TrimSpace(*helperModel),
			BaseURL:      strings.TrimSpace(*baseURL),
		})
		if err != nil {
			return err
		}
		rest = []string{form.Name}
		*provider = form.Provider
		*model = form.Model
		*apiKey = form.APIKey
		*systemPrompt = form.SystemPrompt
		*helperModel = form.HelperModel
		*baseURL = form.BaseURL
	}

	def := agent.Definition{
		Name:         rest[0],
		Provider:     strings.TrimSpace(*provider),
		Model:        strings.TrimSpace(*model),
		APIKey:       strings.TrimSpace(*apiKey),
		SystemPrompt: strings.TrimSpace(*systemPrompt),
		HelperModel:  strings.TrimSpace(*helperModel),
		BaseURL:      strings.TrimSpace(*baseURL),
	}

	if err := cfg.AddAgent(def); err != nil {
		return err
	}
	if err := config.Save(cfg); err != nil {
		return err
	}

	if _, err := fmt.Fprintf(w, "Added agent %q.\n", def.Name); err != nil {
		return err
	}
	if len(cfg.Agents) == 1 {
		_, err := fmt.Fprintf(w, "Set %q as the default agent.\n", def.Name)
		return err
	}
	return nil
}

func runAgentUse(w io.Writer, cfg *config.Config, args []string) error {
	if len(args) == 0 {
		name, err := ui.RunAgentSelect("Use Which Agent?", agentNames(cfg))
		if err != nil {
			return err
		}
		args = []string{name}
	}
	if len(args) != 1 {
		return errors.New("usage: heyou agent use <name>")
	}
	name := args[0]
	if _, ok := cfg.Agent(name); !ok {
		return fmt.Errorf("agent %q not found", name)
	}

	state, err := session.LoadOrCreate(cfg.DefaultAgent)
	if err != nil {
		return err
	}
	state.CurrentAgent = name
	if err := session.Save(state); err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "Current terminal session now uses agent %q.\n", name)
	return err
}

func runAgentCurrent(w io.Writer, cfg *config.Config) error {
	state, err := session.LoadOrCreate(cfg.DefaultAgent)
	if err != nil {
		return err
	}
	if state.CurrentAgent == "" {
		_, err := fmt.Fprintln(w, "No current agent is set for this terminal session.")
		return err
	}
	_, err = fmt.Fprintln(w, state.CurrentAgent)
	return err
}

func runAgentDefault(w io.Writer, cfg *config.Config, args []string) error {
	switch len(args) {
	case 0:
		if cfg.DefaultAgent == "" {
			_, err := fmt.Fprintln(w, "No default agent is configured.")
			return err
		}
		_, err := fmt.Fprintln(w, cfg.DefaultAgent)
		return err
	case 1:
		if err := cfg.SetDefaultAgent(args[0]); err != nil {
			return err
		}
		if err := config.Save(cfg); err != nil {
			return err
		}
		_, err := fmt.Fprintf(w, "Default agent set to %q for new terminal sessions.\n", args[0])
		return err
	default:
		return errors.New("usage: heyou agent default [name]")
	}
}

func runAgentDelete(w io.Writer, cfg *config.Config, args []string) error {
	if len(args) == 0 {
		name, err := ui.RunAgentSelect("Delete Which Agent?", agentNames(cfg))
		if err != nil {
			return err
		}
		args = []string{name}
	}
	if len(args) != 1 {
		return errors.New("usage: heyou agent delete <name>")
	}
	name := args[0]
	if err := cfg.DeleteAgent(name); err != nil {
		return err
	}
	if err := config.Save(cfg); err != nil {
		return err
	}
	if state, err := session.LoadOrCreate(cfg.DefaultAgent); err == nil && state.CurrentAgent == name {
		state.CurrentAgent = cfg.DefaultAgent
		_ = session.Save(state)
	}
	if _, err := fmt.Fprintf(w, "Deleted agent %q.\n", name); err != nil {
		return err
	}
	if len(cfg.Agents) == 1 {
		_, err := fmt.Fprintf(w, "Set %q as the default agent because it is the only remaining agent.\n", cfg.Agents[0].Name)
		return err
	}
	return nil
}

func runAgentEdit(w io.Writer, cfg *config.Config, args []string) error {
	fs := flag.NewFlagSet("heyou agent edit", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	model := fs.String("model", "", "Primary model identifier")
	apiKey := fs.String("api-key", "", "Provider API key")
	systemPrompt := fs.String("system-prompt", "", "System prompt override")
	helperModel := fs.String("helper-model", "", "Optional helper model")
	baseURL := fs.String("base-url", "", "Optional provider base URL")
	providerName := fs.String("provider", "", "Provider: openai, claude, ollama")

	if err := fs.Parse(args); err != nil {
		return err
	}
	rest := fs.Args()
	if len(rest) == 0 {
		name, err := ui.RunAgentSelect("Edit Which Agent?", agentNames(cfg))
		if err != nil {
			return err
		}
		rest = []string{name}
	}
	if len(rest) != 1 {
		return errors.New("usage: heyou agent edit [flags] <name>")
	}

	noExplicitEdits := strings.TrimSpace(*model) == "" &&
		strings.TrimSpace(*apiKey) == "" &&
		strings.TrimSpace(*systemPrompt) == "" &&
		strings.TrimSpace(*helperModel) == "" &&
		strings.TrimSpace(*baseURL) == "" &&
		strings.TrimSpace(*providerName) == ""

	if noExplicitEdits {
		existing, ok := cfg.Agent(rest[0])
		if !ok {
			return fmt.Errorf("agent %q not found", rest[0])
		}
		form, err := ui.RunAgentForm("Edit Agent", ui.AgentFormData{
			Name:         existing.Name,
			Provider:     existing.Provider,
			Model:        existing.Model,
			APIKey:       existing.APIKey,
			SystemPrompt: existing.SystemPrompt,
			HelperModel:  existing.HelperModel,
			BaseURL:      existing.BaseURL,
		})
		if err != nil {
			return err
		}
		if form.Name != existing.Name {
			return errors.New("renaming agents is not supported yet")
		}
		*providerName = form.Provider
		*model = form.Model
		*apiKey = form.APIKey
		*systemPrompt = form.SystemPrompt
		*helperModel = form.HelperModel
		*baseURL = form.BaseURL
	}

	if err := cfg.UpdateAgent(rest[0], func(def *agent.Definition) error {
		if strings.TrimSpace(*model) != "" {
			def.Model = strings.TrimSpace(*model)
		}
		if strings.TrimSpace(*apiKey) != "" {
			def.APIKey = strings.TrimSpace(*apiKey)
		}
		if strings.TrimSpace(*systemPrompt) != "" {
			def.SystemPrompt = strings.TrimSpace(*systemPrompt)
		}
		if strings.TrimSpace(*helperModel) != "" {
			def.HelperModel = strings.TrimSpace(*helperModel)
		}
		if strings.TrimSpace(*baseURL) != "" {
			def.BaseURL = strings.TrimSpace(*baseURL)
		}
		if strings.TrimSpace(*providerName) != "" {
			def.Provider = strings.TrimSpace(*providerName)
		}
		return nil
	}); err != nil {
		return err
	}
	if err := config.Save(cfg); err != nil {
		return err
	}
	_, err := fmt.Fprintf(w, "Updated agent %q.\n", rest[0])
	return err
}

func runPrompt(w io.Writer, cfg *config.Config, prompt string, modeOverride string) error {
	state, err := session.LoadOrCreate(cfg.DefaultAgent)
	if err != nil {
		return err
	}
	def, client, err := resolveRuntime(cfg, state)
	if err != nil {
		return err
	}
	state.LastPrompt = prompt
	state.LastWorkingDir, _ = os.Getwd()
	modeValue := state.LastMode
	if strings.TrimSpace(modeOverride) != "" {
		modeValue = modeOverride
	}
	mode, err := runtime.ParseMode(modeValue)
	if err != nil {
		return err
	}
	state.LastMode = string(mode)
	if err := session.Save(state); err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	done := make(chan struct{})
	var spinWG sync.WaitGroup
	stopSpinner := sync.OnceFunc(func() {
		close(done)
		spinWG.Wait()
		if stdoutFile, ok := w.(*os.File); ok && term.IsTerminal(int(stdoutFile.Fd())) {
			fmt.Fprintln(w)
		}
	})
	if stdoutFile, ok := w.(*os.File); ok && term.IsTerminal(int(stdoutFile.Fd())) {
		spinWG.Add(1)
		go func() {
			defer spinWG.Done()
			runSpinner(w, done, "Connecting to AI")
		}()
	}

	runner := runtime.Runner{
		Client:  client,
		Agent:   *def,
		State:   state,
		RootDir: state.LastWorkingDir,
		Shell:   shellPath(),
		Observer: stopOnFirstEventObserver{
			inner: runtime.TerminalObserver{Writer: w},
			stop:  stopSpinner,
		},
		Prompter: runtime.TerminalPrompter{Reader: os.Stdin, Writer: w},
	}
	fmt.Fprintf(w, "%s\n", colorize(prompt, "205"))
	response, err := runner.Run(ctx, prompt, mode)
	stopSpinner()
	if err != nil {
		return err
	}
	if err := session.Save(state); err != nil {
		return err
	}
	_ = response
	return nil
}

func runPromptInteractive(cfg *config.Config, state *session.State, prompt string) ([]string, error) {
	def, client, err := resolveRuntime(cfg, state)
	if err != nil {
		return nil, err
	}
	state.LastPrompt = prompt
	state.LastWorkingDir, _ = os.Getwd()
	mode, err := runtime.ParseMode(state.LastMode)
	if err != nil {
		return nil, err
	}

	observer := &runtime.BufferObserver{}
	runner := runtime.Runner{
		Client:   client,
		Agent:    *def,
		State:    state,
		RootDir:  state.LastWorkingDir,
		Shell:    shellPath(),
		Observer: observer,
		Prompter: runtime.RejectAllPrompter{},
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, err = runner.Run(ctx, prompt, mode)
	if saveErr := session.Save(state); err == nil && saveErr != nil {
		err = saveErr
	}
	return observer.Lines, err
}

func runMode(w io.Writer, cfg *config.Config, args []string) error {
	state, err := session.LoadOrCreate(cfg.DefaultAgent)
	if err != nil {
		return err
	}
	switch len(args) {
	case 0:
		current, err := runtime.ParseMode(state.LastMode)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(w, current)
		return err
	case 1:
		mode, err := runtime.ParseMode(args[0])
		if err != nil {
			return err
		}
		state.LastMode = string(mode)
		if err := session.Save(state); err != nil {
			return err
		}
		_, err = fmt.Fprintf(w, "Current terminal session mode set to %q.\n", mode)
		return err
	default:
		mode, err := runtime.ParseMode(args[0])
		if err != nil {
			return err
		}
		return runPrompt(w, cfg, strings.Join(args[1:], " "), string(mode))
	}
}

func resolveRuntime(cfg *config.Config, state *session.State) (*agent.Definition, provider.Client, error) {
	if strings.TrimSpace(state.CurrentAgent) == "" {
		return nil, nil, errors.New("no active agent for this terminal session")
	}
	def, ok := cfg.Agent(state.CurrentAgent)
	if !ok {
		return nil, nil, fmt.Errorf("active agent %q is not present in config", state.CurrentAgent)
	}
	client, err := provider.New(*def)
	if err != nil {
		return nil, nil, err
	}
	return def, client, nil
}

func printUsage(w io.Writer) {
	fmt.Fprintf(w, `heyou runs a terminal-scoped CLI agent.

Usage:
  heyou --mode auto "prompt"
  heyou "prompt"
  heyou
  heyou mode
  heyou mode <print|auto|full>
  heyou mode <print|auto|full> "prompt"
  heyou agents
  heyou agent new [flags] <name>
  heyou agent edit [flags] <name>
  heyou agent current
  heyou agent use <name>
  heyou agent default [name]
  heyou agent delete <name>

Notes:
  - Bare heyou opens an interactive Bubble Tea prompt.
  - Terminal session state is stored temporarily under %s.
  - The first run in a terminal snapshots the current default agent.
`, session.Root())
}

func printAgentUsage(w io.Writer) {
	fmt.Fprintln(w, `Usage:
  heyou agent new [flags] <name>
  heyou agent edit [flags] <name>
  heyou agent current
  heyou agent use <name>
  heyou agent default [name]
  heyou agent delete <name>`)
}

func colorize(label string, color string) string {
	return fmt.Sprintf("\x1b[38;5;%sm%s\x1b[0m", color, label)
}

type stopOnFirstEventObserver struct {
	inner runtime.Observer
	stop  func()
}

func (o stopOnFirstEventObserver) Event(event runtime.Event) {
	if o.stop != nil {
		o.stop()
	}
	o.inner.Event(event)
}

func runSpinner(w io.Writer, done <-chan struct{}, label string) {
	frames := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
	ticker := time.NewTicker(120 * time.Millisecond)
	defer ticker.Stop()
	index := 0

	for {
		select {
		case <-done:
			fmt.Fprintf(w, "\r%s\r", strings.Repeat(" ", len(label)+4))
			return
		case <-ticker.C:
			fmt.Fprintf(w, "\r%s %s", frames[index%len(frames)], label)
			index++
		}
	}
}

func blankFallback(value string, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func shellPath() string {
	if shell := strings.TrimSpace(os.Getenv("SHELL")); shell != "" {
		return shell
	}
	return "/bin/sh"
}

func firstOrEmpty(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

func agentNames(cfg *config.Config) []string {
	names := make([]string, 0, len(cfg.Agents))
	for _, def := range cfg.Agents {
		names = append(names, def.Name)
	}
	return names
}

func normalizeLongFlags(args []string) []string {
	out := make([]string, 0, len(args))
	for _, arg := range args {
		if strings.HasPrefix(arg, "--mode=") {
			out = append(out, "-mode="+strings.TrimPrefix(arg, "--mode="))
			continue
		}
		if arg == "--mode" {
			out = append(out, "-mode")
			continue
		}
		out = append(out, arg)
	}
	return out
}
