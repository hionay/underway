package panes

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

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

// split relies on Rex passing argv through unchanged. Both commands default to underway's own pane.
func (rexPanes) split(ctx context.Context, r run.Runner, cwd, label string, argv []string) error {
	args := append([]string{"split", "--split=" + bestFit(ctx, r), "--cwd", cwd, "--label", label, "--json", "--", "sh", "-c", holdOnFail, "sh"}, argv...)
	_, err := r.Output(ctx, "rex", args...)
	return err
}

// bestFit is the side that halves the longer edge of underway's pane, like the app's Split Pane
// Best Fit, which can't take a command. Rex's own default, right, when the size is unknown.
func bestFit(ctx context.Context, r run.Runner) string {
	var v struct {
		Cols  int `json:"columns"`
		Rows  int `json:"rows"`
		CellW int `json:"cell_width_px"`
		CellH int `json:"cell_height_px"`
	}
	out, err := r.Output(ctx, "rex", "block", "call", "size")
	if err == nil && json.Unmarshal(out, &v) == nil && v.Rows*v.CellH > v.Cols*v.CellW {
		return "below"
	}
	return "right"
}

// focus focuses the block on the server, which is enough within underway's own tab. For another
// tab the Rex app is asked to go there too; it refuses unless its Remote Control setting is on.
func (rexPanes) focus(ctx context.Context, r run.Runner, id string) error {
	if _, err := r.Output(ctx, "rex", "block", "focus", id); err != nil {
		return err
	}
	out, err := r.Output(ctx, "rex", "session", "inspect", "--json")
	if err != nil {
		return err
	}
	var v struct {
		ID      string `json:"session_id"`
		Windows []struct {
			ID     string `json:"window_id"`
			Label  string `json:"label"`
			Layers []struct {
				Blocks []struct {
					ID string `json:"block_id"`
				} `json:"blocks"`
			} `json:"layers"`
		} `json:"windows"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return err
	}
	for _, w := range v.Windows {
		var has, own bool
		for _, l := range w.Layers {
			for _, b := range l.Blocks {
				has = has || b.ID == id
				own = own || b.ID == os.Getenv("REX_BLOCK")
			}
		}
		if !has || own {
			continue
		}
		if _, err := r.Output(ctx, "rex", "do", "session.select", "session_id="+v.ID, "window_id="+w.ID); err != nil {
			return fmt.Errorf("pane is in tab %q, can't switch to it: %w", w.Label, err)
		}
	}
	return nil
}

func (rexPanes) send(ctx context.Context, r run.Runner, id, text string) error {
	if _, err := r.Output(ctx, "rex", "block", "send", "-b", id, "--", text); err != nil {
		return err
	}
	_, err := r.Output(ctx, "rex", "block", "send-key", "-b", id, "enter")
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
