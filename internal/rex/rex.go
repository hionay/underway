// Package rex drives Rex panes (blocks) through the rex CLI.
package rex

import (
	"context"
	"encoding/json"
	"os"

	"github.com/hionay/plandeck/internal/run"
)

// Available reports whether plandeck runs inside a Rex pane.
func Available() bool { return os.Getenv("REX_BLOCK") != "" }

// Blocks returns block ids by label. With duplicate labels the last one listed wins.
func Blocks(ctx context.Context, r run.Runner) (map[string]string, error) {
	out, err := r.Output(ctx, "rex", "block", "ls", "--json")
	if err != nil {
		return nil, err
	}
	var v struct {
		Blocks []struct {
			ID    string `json:"block_id"`
			Label string `json:"label"`
		} `json:"blocks"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return nil, err
	}
	m := make(map[string]string, len(v.Blocks))
	for _, b := range v.Blocks {
		m[b.Label] = b.ID
	}
	return m, nil
}

// Split opens a labelled pane in cwd running argv. Rex passes argv through unchanged, no shell re-quoting.
// --keep-open leaves the pane up after claude exits, so a failed start shows its error, as pgo's shell did.
func Split(ctx context.Context, r run.Runner, cwd, label string, argv []string) error {
	args := append([]string{"split", "--cwd", cwd, "--label", label, "--keep-open", "--json", "--"}, argv...)
	_, err := r.Output(ctx, "rex", args...)
	return err
}

// Focus focuses block id.
func Focus(ctx context.Context, r run.Runner, id string) error {
	_, err := r.Output(ctx, "rex", "block", "focus", id)
	return err
}

// Send pastes text into block id and presses Enter.
func Send(ctx context.Context, r run.Runner, id, text string) error {
	_, err := r.Output(ctx, "rex", "block", "send", "-b", id, "--submit", "--", text)
	return err
}

// Capture returns block id's screen with trailing blank lines removed.
func Capture(ctx context.Context, r run.Runner, id string) (string, error) {
	out, err := r.Output(ctx, "rex", "block", "capture", "-b", id, "--trim")
	return string(out), err
}

// Close closes block id.
func Close(ctx context.Context, r run.Runner, id string) error {
	_, err := r.Output(ctx, "rex", "block", "close", id)
	return err
}
