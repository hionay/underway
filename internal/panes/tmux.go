package panes

import (
	"context"
	"os"
	"strings"

	"github.com/hionay/underway/internal/run"
)

type tmuxPanes struct{}

// The label lives in a pane user option: claude rewrites the pane title with escape sequences.
const labelOpt = "@underway_label"

func (tmuxPanes) blocks(ctx context.Context, r run.Runner) (map[string]string, error) {
	out, err := r.Output(ctx, "tmux", "list-panes", "-a", "-F", "#{pane_id}\t#{"+labelOpt+"}")
	if err != nil {
		return nil, err
	}
	m := map[string]string{}
	for line := range strings.SplitSeq(string(out), "\n") {
		if id, label, ok := strings.Cut(line, "\t"); ok && label != "" {
			m[label] = id
		}
	}
	return m, nil
}

// split splits underway's own pane (not the session's active one) and focuses the new pane, like Rex.
func (tmuxPanes) split(ctx context.Context, r run.Runner, cwd, label string, argv []string) error {
	args := append([]string{"split-window", "-h", "-t", os.Getenv("TMUX_PANE"), "-P", "-F", "#{pane_id}", "-c", cwd, "--", "sh", "-c", holdOnFail, "sh"}, argv...)
	out, err := r.Output(ctx, "tmux", args...)
	if err != nil {
		return err
	}
	_, err = r.Output(ctx, "tmux", "set-option", "-p", "-t", strings.TrimSpace(string(out)), labelOpt, label)
	return err
}

func (tmuxPanes) focus(ctx context.Context, r run.Runner, id string) error {
	if _, err := r.Output(ctx, "tmux", "select-window", "-t", id); err != nil {
		return err
	}
	_, err := r.Output(ctx, "tmux", "select-pane", "-t", id)
	return err
}

// send pastes in bracketed mode so the Enter after it can't be swallowed into the paste.
func (tmuxPanes) send(ctx context.Context, r run.Runner, id, text string) error {
	if _, err := r.Output(ctx, "tmux", "set-buffer", "-b", "underway", "--", text); err != nil {
		return err
	}
	if _, err := r.Output(ctx, "tmux", "paste-buffer", "-p", "-d", "-b", "underway", "-t", id); err != nil {
		return err
	}
	_, err := r.Output(ctx, "tmux", "send-keys", "-t", id, "Enter")
	return err
}

// capture sees only the visible screen, not scrollback.
func (tmuxPanes) capture(ctx context.Context, r run.Runner, id string) (string, error) {
	out, err := r.Output(ctx, "tmux", "capture-pane", "-p", "-t", id)
	return strings.TrimRight(string(out), "\n") + "\n", err
}

func (tmuxPanes) close(ctx context.Context, r run.Runner, id string) error {
	_, err := r.Output(ctx, "tmux", "kill-pane", "-t", id)
	return err
}
