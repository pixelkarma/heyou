package runtime

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strings"
)

type TerminalObserver struct {
	Writer io.Writer
}

func (o TerminalObserver) Event(event Event) {
	switch event.Kind {
	case "assistant":
		fmt.Fprintf(o.Writer, "%s\n\n", event.Text)
	case "status":
		fmt.Fprintf(o.Writer, "%s %s\n", colorize("status", "220"), event.Text)
	case "warning":
		fmt.Fprintf(o.Writer, "%s %s\n", colorize("warning", "203"), event.Text)
	case "plan":
		fmt.Fprintf(o.Writer, "%s %s\n", colorize("plan", "111"), event.Text)
		fmt.Fprintf(o.Writer, "  %s %s\n", colorize("workdir", "69"), event.Workdir)
		fmt.Fprintf(o.Writer, "  %s %s\n", colorize("risk", "214"), event.Risk.String())
		fmt.Fprintf(o.Writer, "  %s %s\n", colorize("$", "45"), event.Command)
	case "command":
		fmt.Fprintf(o.Writer, "%s %s\n", colorize("exec", "45"), event.Command)
		fmt.Fprintf(o.Writer, "%s %s\n", colorize("dir", "69"), event.Workdir)
	case "stdout":
		fmt.Fprintf(o.Writer, "%s %s\n", colorize("out", "250"), event.Text)
	case "stderr":
		fmt.Fprintf(o.Writer, "%s %s\n", colorize("err", "196"), event.Text)
	}
}

type TerminalPrompter struct {
	Reader io.Reader
	Writer io.Writer
}

func (p TerminalPrompter) Approve(ctx context.Context, actions []PlannedAction) (map[int]bool, error) {
	decisions := map[int]bool{}
	reader := bufio.NewReader(p.Reader)

	for _, action := range actions {
		if !action.NeedsPrompt {
			decisions[action.Index] = true
			continue
		}

		fmt.Fprintf(p.Writer, "%s approve action %d? [y/N] %s\n", colorize("confirm", "226"), action.Index+1, action.Action.Rationale)
		fmt.Fprintf(p.Writer, "  %s %s\n", colorize("risk", "214"), action.Risk.String())
		fmt.Fprintf(p.Writer, "  %s %s\n", colorize("$", "45"), action.Action.Command)

		select {
		case <-ctx.Done():
			return decisions, ctx.Err()
		default:
		}

		line, err := reader.ReadString('\n')
		if err != nil && err != io.EOF {
			return decisions, err
		}
		answer := strings.ToLower(strings.TrimSpace(line))
		decisions[action.Index] = answer == "y" || answer == "yes"
	}

	return decisions, nil
}

type BufferObserver struct {
	Lines []string
}

func (o *BufferObserver) Event(event Event) {
	switch event.Kind {
	case "assistant":
		o.Lines = append(o.Lines, event.Text)
	case "status", "warning", "stdout", "stderr":
		o.Lines = append(o.Lines, fmt.Sprintf("%s: %s", event.Kind, event.Text))
	case "plan":
		o.Lines = append(o.Lines, fmt.Sprintf("plan: %s | %s | %s", event.Text, event.Risk.String(), event.Command))
	case "command":
		o.Lines = append(o.Lines, fmt.Sprintf("exec: %s", event.Command))
	}
}

func colorize(label string, color string) string {
	return fmt.Sprintf("\x1b[38;5;%sm%s\x1b[0m", color, label)
}
