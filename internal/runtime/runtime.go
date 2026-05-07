package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"regexp"
	goruntime "runtime"
	"strings"
	"sync"

	"github.com/admin/heyou/internal/agent"
	"github.com/admin/heyou/internal/provider"
	"github.com/admin/heyou/internal/session"
)

const maxIterations = 8
const maxCapturedOutput = 24000

type Mode string

const (
	ModePrint Mode = "print"
	ModeAuto  Mode = "auto"
	ModeFull  Mode = "full"
)

type Runner struct {
	Client   provider.Client
	Agent    agent.Definition
	State    *session.State
	RootDir  string
	Shell    string
	Observer Observer
	Prompter Prompter
}

type Observer interface {
	Event(Event)
}

type Event struct {
	Kind    string
	Text    string
	Command string
	Workdir string
	Risk    Risk
}

type Prompter interface {
	Approve(context.Context, []PlannedAction) (map[int]bool, error)
}

type PlannedAction struct {
	Index       int
	Action      Action
	Risk        Risk
	WillRun     bool
	NeedsPrompt bool
}

type Turn struct {
	Message string   `json:"message"`
	Done    bool     `json:"done"`
	Actions []Action `json:"actions"`
}

type Action struct {
	Kind      string `json:"kind"`
	Command   string `json:"command"`
	Workdir   string `json:"workdir"`
	Rationale string `json:"rationale"`
}

type CommandResult struct {
	Command    string `json:"command"`
	Workdir    string `json:"workdir"`
	ExitCode   int    `json:"exit_code"`
	Stdout     string `json:"stdout"`
	Stderr     string `json:"stderr"`
	Skipped    bool   `json:"skipped"`
	SkipReason string `json:"skip_reason,omitempty"`
}

type Risk struct {
	Labels []string
}

func (r Risk) String() string {
	if len(r.Labels) == 0 {
		return "safe"
	}
	return strings.Join(r.Labels, ", ")
}

func (r Risk) NeedsApproval() bool {
	for _, label := range r.Labels {
		switch label {
		case "destructive", "out-of-cwd", "privilege", "network":
			return true
		}
	}
	return false
}

type terminalSessionContext struct {
	OS    string `json:"os"`
	Shell string `json:"shell"`
	Cwd   string `json:"cwd"`
	Mode  string `json:"mode"`
}

func ParseMode(raw string) (Mode, error) {
	switch strings.TrimSpace(raw) {
	case "", string(ModePrint):
		return ModePrint, nil
	case string(ModeAuto):
		return ModeAuto, nil
	case string(ModeFull):
		return ModeFull, nil
	default:
		return "", fmt.Errorf("unknown mode %q", raw)
	}
}

func (r *Runner) Run(ctx context.Context, prompt string, mode Mode) (string, error) {
	if r.Observer == nil {
		r.Observer = NopObserver{}
	}
	if r.Prompter == nil {
		r.Prompter = RejectAllPrompter{}
	}
	if strings.TrimSpace(r.RootDir) == "" {
		return "", fmt.Errorf("root directory is required")
	}
	if strings.TrimSpace(r.Shell) == "" {
		r.Shell = "/bin/sh"
	}

	followUp := prompt
	var lastMessage string
	for iteration := 1; iteration <= maxIterations; iteration++ {
		turn, err := r.planTurn(ctx, followUp, mode)
		if err != nil {
			return lastMessage, err
		}
		lastMessage = strings.TrimSpace(turn.Message)
		if lastMessage != "" {
			r.emit("assistant", lastMessage)
		}
		if turn.Done && len(turn.Actions) == 0 {
			return lastMessage, nil
		}
		if len(turn.Actions) == 0 {
			if lastMessage != "" {
				return lastMessage, nil
			}
			return lastMessage, fmt.Errorf("agent did not produce any executable action or final answer")
		}

		planned := r.planBatch(turn.Actions, mode)
		r.showPlan(planned)

		if mode == ModePrint {
			r.emit("status", fmt.Sprintf("print mode: rerun with `heyou mode auto %q` or `heyou mode full %q` to execute", prompt, prompt))
			return lastMessage, nil
		}

		approvals := map[int]bool{}
		var approvalErr error
		if mode == ModeAuto {
			approvals, approvalErr = r.Prompter.Approve(ctx, planned)
			if approvalErr != nil {
				return lastMessage, approvalErr
			}
		}

		results := make([]CommandResult, 0, len(planned))
		for _, item := range planned {
			if mode == ModeAuto && item.NeedsPrompt && !approvals[item.Index] {
				results = append(results, CommandResult{
					Command:    item.Action.Command,
					Workdir:    item.Action.Workdir,
					Skipped:    true,
					SkipReason: "user declined approval",
					ExitCode:   -1,
				})
				r.emit("warning", fmt.Sprintf("skipped: %s", item.Action.Command))
				continue
			}

			result, execErr := r.execute(ctx, item.Action)
			results = append(results, result)
			if execErr != nil {
				r.emit("warning", execErr.Error())
			}
		}

		payload, err := json.Marshal(struct {
			OriginalPrompt string          `json:"original_prompt"`
			Results        []CommandResult `json:"results"`
		}{
			OriginalPrompt: prompt,
			Results:        results,
		})
		if err != nil {
			return lastMessage, fmt.Errorf("marshal command results: %w", err)
		}

		followUp = "The previous shell commands have completed. Review the results and decide the next step.\nJSON results:\n" + string(payload)
	}

	return lastMessage, fmt.Errorf("agent exceeded %d iterations", maxIterations)
}

func (r *Runner) planTurn(ctx context.Context, prompt string, mode Mode) (Turn, error) {
	schema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"message": map[string]any{"type": "string"},
			"done":    map[string]any{"type": "boolean"},
			"actions": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"kind":      map[string]any{"type": "string", "enum": []string{"shell"}},
						"command":   map[string]any{"type": "string"},
						"workdir":   map[string]any{"type": "string"},
						"rationale": map[string]any{"type": "string"},
					},
					"required":             []string{"kind", "command", "workdir", "rationale"},
					"additionalProperties": false,
				},
			},
		},
		"required":             []string{"message", "done", "actions"},
		"additionalProperties": false,
	}

	ctxInfo := terminalSessionContext{
		OS:    runtimeOS(),
		Shell: r.Shell,
		Cwd:   r.RootDir,
		Mode:  string(mode),
	}
	info, _ := json.Marshal(ctxInfo)

	system := strings.TrimSpace(strings.Join([]string{
		r.Agent.SystemPrompt,
		"You are heyou, a terminal CLI agent.",
		"Respond with JSON only and match the provided schema.",
		"You can only act by proposing shell commands.",
		"Prefer small, explicit batches of 1-3 commands.",
		"Never ask the user to manually type commands if you can propose them as shell actions.",
		"Never use interactive commands or editors.",
		"Never use `cd` inside a command. Put the directory in `workdir` instead.",
		"Use relative workdirs like `.` or `subdir` when possible.",
		"When the task is complete, set done=true and actions=[] and summarize what happened.",
		"If more information is needed, gather it with shell commands rather than guessing.",
		"Context: " + string(info),
	}, "\n"))

	resp, err := r.Client.Run(ctx, r.State, r.Agent, provider.Request{
		Prompt: prompt,
		System: system,
		JSONSchema: &provider.JSONSchema{
			Name:        "heyou_turn",
			Description: "A single shell-agent planning turn",
			Schema:      schema,
			Strict:      true,
		},
	})
	if err != nil {
		return Turn{}, err
	}

	var turn Turn
	if err := json.Unmarshal([]byte(resp.Text), &turn); err != nil {
		return Turn{}, fmt.Errorf("parse planning response: %w\nraw: %s", err, resp.Text)
	}
	return turn, nil
}

func (r *Runner) planBatch(actions []Action, mode Mode) []PlannedAction {
	planned := make([]PlannedAction, 0, len(actions))
	for i, action := range actions {
		risk := classifyRisk(r.RootDir, action)
		item := PlannedAction{
			Index:       i,
			Action:      normalizeAction(action),
			Risk:        risk,
			WillRun:     mode == ModeFull || (mode == ModeAuto && !risk.NeedsApproval()),
			NeedsPrompt: mode == ModeAuto && risk.NeedsApproval(),
		}
		planned = append(planned, item)
	}
	return planned
}

func (r *Runner) showPlan(actions []PlannedAction) {
	r.emit("status", fmt.Sprintf("proposed %d action(s)", len(actions)))
	for _, item := range actions {
		r.Observer.Event(Event{
			Kind:    "plan",
			Text:    fmt.Sprintf("[%d] %s", item.Index+1, item.Action.Rationale),
			Command: item.Action.Command,
			Workdir: item.Action.Workdir,
			Risk:    item.Risk,
		})
	}
}

func (r *Runner) execute(ctx context.Context, action Action) (CommandResult, error) {
	workdir := resolveWorkdir(r.RootDir, action.Workdir)
	r.Observer.Event(Event{
		Kind:    "command",
		Command: action.Command,
		Workdir: workdir,
		Risk:    classifyRisk(r.RootDir, action),
	})

	cmd := exec.CommandContext(ctx, r.Shell, "-lc", action.Command)
	cmd.Dir = workdir

	var stdoutBuf bytes.Buffer
	var stderrBuf bytes.Buffer
	stdoutWriter := &lineRelay{kind: "stdout", observer: r.Observer, mirror: &stdoutBuf}
	stderrWriter := &lineRelay{kind: "stderr", observer: r.Observer, mirror: &stderrBuf}
	cmd.Stdout = stdoutWriter
	cmd.Stderr = stderrWriter
	cmd.Stdin = nil

	err := cmd.Run()
	stdoutWriter.Flush()
	stderrWriter.Flush()

	result := CommandResult{
		Command:  action.Command,
		Workdir:  workdir,
		ExitCode: 0,
		Stdout:   truncateText(stdoutBuf.String(), maxCapturedOutput),
		Stderr:   truncateText(stderrBuf.String(), maxCapturedOutput),
	}
	if err != nil {
		result.ExitCode = exitCodeOf(err)
		return result, fmt.Errorf("command failed (exit %d): %s", result.ExitCode, action.Command)
	}
	return result, nil
}

func normalizeAction(action Action) Action {
	action.Kind = strings.TrimSpace(action.Kind)
	if action.Kind == "" {
		action.Kind = "shell"
	}
	action.Workdir = strings.TrimSpace(action.Workdir)
	if action.Workdir == "" {
		action.Workdir = "."
	}
	return action
}

func classifyRisk(root string, action Action) Risk {
	command := strings.TrimSpace(action.Command)
	workdir := resolveWorkdir(root, action.Workdir)
	labels := make([]string, 0, 4)

	if !isWithinRoot(root, workdir) {
		labels = append(labels, "out-of-cwd")
	}
	if destructivePattern.MatchString(command) {
		labels = append(labels, "destructive")
	} else if writePattern.MatchString(command) {
		labels = append(labels, "writes")
	}
	if privilegePattern.MatchString(command) {
		labels = append(labels, "privilege")
	}
	if networkPattern.MatchString(command) {
		labels = append(labels, "network")
	}
	return Risk{Labels: dedupe(labels)}
}

func resolveWorkdir(root string, requested string) string {
	req := strings.TrimSpace(requested)
	if req == "" || req == "." {
		return root
	}
	if filepath.IsAbs(req) {
		return filepath.Clean(req)
	}
	return filepath.Clean(filepath.Join(root, req))
}

func isWithinRoot(root string, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel == "." || (!strings.HasPrefix(rel, "..") && rel != "..")
}

func exitCodeOf(err error) int {
	var exitErr *exec.ExitError
	if errorsAs(err, &exitErr) {
		return exitErr.ExitCode()
	}
	return -1
}

func dedupe(values []string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

func truncateText(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	return text[:limit] + "\n...[truncated]"
}

func (r *Runner) emit(kind string, text string) {
	r.Observer.Event(Event{Kind: kind, Text: text})
}

type lineRelay struct {
	kind     string
	observer Observer
	mirror   io.Writer
	mu       sync.Mutex
	buf      strings.Builder
}

func (l *lineRelay) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, err := l.mirror.Write(p); err != nil {
		return 0, err
	}
	for _, b := range p {
		if b == '\n' {
			l.flushLocked()
			continue
		}
		l.buf.WriteByte(b)
	}
	return len(p), nil
}

func (l *lineRelay) Flush() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.flushLocked()
}

func (l *lineRelay) flushLocked() {
	if l.buf.Len() == 0 {
		return
	}
	l.observer.Event(Event{Kind: l.kind, Text: l.buf.String()})
	l.buf.Reset()
}

type NopObserver struct{}

func (NopObserver) Event(Event) {}

type RejectAllPrompter struct{}

func (RejectAllPrompter) Approve(context.Context, []PlannedAction) (map[int]bool, error) {
	return map[int]bool{}, nil
}

var (
	destructivePattern = regexp.MustCompile(`(^|\s)(rm|mv|chmod|chown|kill|pkill|dd|mkfs|diskutil|git\s+reset|git\s+clean|sed\s+-i|perl\s+-pi)(\s|$)`)
	writePattern       = regexp.MustCompile(`(^|\s)(touch|mkdir|cp|tee|cat\s+>|printf\s+.*>|echo\s+.*>|install)(\s|$)|>>|(^|[^>])>($|[^>])`)
	privilegePattern   = regexp.MustCompile(`(^|\s)(sudo|su)(\s|$)`)
	networkPattern     = regexp.MustCompile(`(^|\s)(curl|wget|ssh|scp|rsync|nc|ncat|telnet|git\s+clone|brew\s+install|apt-get|yum|dnf)(\s|$)`)
)

func runtimeOS() string {
	return goruntime.GOOS
}

// errorsAs is wrapped so tests can stub it if needed later.
var errorsAs = func(err error, target any) bool {
	return errors.As(err, target)
}
