package panes

import (
	"context"
	"encoding/json"

	"github.com/hionay/underway/internal/run"
)

type rexPanes struct{}

func (rexPanes) blocks(ctx context.Context, r run.Runner) (map[string]string, error) {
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

// split relies on Rex passing argv through unchanged.
func (rexPanes) split(ctx context.Context, r run.Runner, cwd, label string, argv []string) error {
	args := append([]string{"split", "--cwd", cwd, "--label", label, "--json", "--", "sh", "-c", holdOnFail, "sh"}, argv...)
	_, err := r.Output(ctx, "rex", args...)
	return err
}

func (rexPanes) focus(ctx context.Context, r run.Runner, id string) error {
	_, err := r.Output(ctx, "rex", "block", "focus", id)
	return err
}

func (rexPanes) send(ctx context.Context, r run.Runner, id, text string) error {
	_, err := r.Output(ctx, "rex", "block", "send", "-b", id, "--submit", "--", text)
	return err
}

func (rexPanes) capture(ctx context.Context, r run.Runner, id string) (string, error) {
	out, err := r.Output(ctx, "rex", "block", "capture", "-b", id, "--trim")
	return string(out), err
}

func (rexPanes) close(ctx context.Context, r run.Runner, id string) error {
	_, err := r.Output(ctx, "rex", "block", "close", id)
	return err
}
