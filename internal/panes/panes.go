// Package panes drives the panes agents run in: Rex blocks or tmux panes, whichever plandeck runs inside.
package panes

import (
	"context"
	"errors"
	"os"

	"github.com/hionay/plandeck/internal/run"
)

type backend interface {
	blocks(ctx context.Context, r run.Runner) (map[string]string, error)
	split(ctx context.Context, r run.Runner, cwd, label string, argv []string) error
	focus(ctx context.Context, r run.Runner, id string) error
	send(ctx context.Context, r run.Runner, id, text string) error
	capture(ctx context.Context, r run.Runner, id string) (string, error)
	close(ctx context.Context, r run.Runner, id string) error
}

var errNone = errors.New("no pane backend: run plandeck inside Rex or tmux")

// current picks Rex over tmux, so a tmux running inside a Rex pane still counts as Rex. It is nil outside both.
func current() backend {
	switch {
	case os.Getenv("REX_BLOCK") != "":
		return rexPanes{}
	case os.Getenv("TMUX") != "":
		return tmuxPanes{}
	}
	return nil
}

// holdOnFail closes the pane when argv exits 0 (claude's /exit) and waits for Enter otherwise, so a failed start shows its error.
const holdOnFail = `"$@" || { printf '\nexited %d, press Enter to close' $?; read _; }`

// Available reports whether plandeck runs inside a Rex or tmux pane.
func Available() bool { return current() != nil }

// Blocks returns pane ids by label. With duplicate labels the last one listed wins.
func Blocks(ctx context.Context, r run.Runner) (map[string]string, error) {
	b := current()
	if b == nil {
		return nil, errNone
	}
	return b.blocks(ctx, r)
}

// Split opens a labelled pane in cwd running argv, without shell re-quoting.
func Split(ctx context.Context, r run.Runner, cwd, label string, argv []string) error {
	b := current()
	if b == nil {
		return errNone
	}
	return b.split(ctx, r, cwd, label, argv)
}

// Focus focuses pane id.
func Focus(ctx context.Context, r run.Runner, id string) error {
	b := current()
	if b == nil {
		return errNone
	}
	return b.focus(ctx, r, id)
}

// Send pastes text into pane id and presses Enter.
func Send(ctx context.Context, r run.Runner, id, text string) error {
	b := current()
	if b == nil {
		return errNone
	}
	return b.send(ctx, r, id, text)
}

// Capture returns pane id's screen with trailing blank lines removed.
func Capture(ctx context.Context, r run.Runner, id string) (string, error) {
	b := current()
	if b == nil {
		return "", errNone
	}
	return b.capture(ctx, r, id)
}

// Close closes pane id.
func Close(ctx context.Context, r run.Runner, id string) error {
	b := current()
	if b == nil {
		return errNone
	}
	return b.close(ctx, r, id)
}
