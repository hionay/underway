package launch

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/hionay/plandeck/internal/plan"
	"github.com/hionay/plandeck/internal/rex"
	"github.com/hionay/plandeck/internal/run"
)

// Step is one close-ritual step: Cmd is shown before Run runs it.
type Step struct {
	Cmd string
	Run func(ctx context.Context) error
}

// CloseSteps lists the close ritual for p, leaving out steps with nothing to do.
// merged reports every PR of p as MERGED; setting done is refused without it.
// No step forces: a dirty worktree or an unmerged branch fails and is reported.
func CloseSteps(ctx context.Context, r run.Runner, p plan.Plan, checkout string, panes map[string]string, merged bool) ([]Step, error) {
	var steps []Step
	if p.Status != "done" && p.Status != "dropped" { // a dropped plan only needs its worktree, branch and pane cleaned up
		if !merged || len(p.PRs) == 0 {
			return nil, fmt.Errorf("%s: not every PR is MERGED (or it has none), close needs them merged", p.Slug)
		}
		steps = append(steps, Step{"set status: done in " + p.Rel, func(context.Context) error { return plan.SetStatus(p.Path, "done") }})
	}
	git := func(args ...string) Step {
		args = append([]string{"-C", checkout}, args...)
		return Step{"git " + strings.Join(args, " "), func(ctx context.Context) error {
			_, err := r.Output(ctx, "git", args...)
			return err
		}}
	}
	if exists(Worktree(checkout, p.Slug)) {
		steps = append(steps, git("worktree", "remove", filepath.Join(".claude", "worktrees", p.Slug)))
	}
	branch := "worktree-" + p.Slug
	if _, err := r.Output(ctx, "git", "-C", checkout, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); err == nil {
		steps = append(steps, git("branch", "-d", branch))
	}
	if id, ok := panes[p.Label()]; ok {
		steps = append(steps, Step{"rex block close " + id, func(ctx context.Context) error { return rex.Close(ctx, r, id) }})
	}
	return steps, nil
}

const handoverPrompt = "Handover: add one line to the ## Log of %s with what is done and what is left, then stop. A fresh session continues from that line."

// Handover sends the handover prompt to p's pane, waits until p's Log changes,
// closes the pane and starts the continue launch in a new one. ctx bounds the wait;
// on timeout the pane is left open.
func Handover(ctx context.Context, r run.Runner, p plan.Plan, checkout string, poll time.Duration) error {
	if !exists(Worktree(checkout, p.Slug)) { // without one, Run would start a fresh implement, not a continue
		return fmt.Errorf("handover: %s has no worktree to continue in", p.Slug)
	}
	id, err := pane(ctx, r, "handover", p.Label())
	if err != nil {
		return err
	}
	before, err := logOf(p)
	if err != nil {
		return err
	}
	if err := rex.Send(ctx, r, id, fmt.Sprintf(handoverPrompt, p.Path)); err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("handover: no new Log line in %s yet, pane left open", p.Rel)
		case <-time.After(poll):
		}
		if now, err := logOf(p); err == nil && now != before { // a read error (file mid-write) retries next poll
			break
		}
	}
	ctx = context.WithoutCancel(ctx) // the deadline bounds the wait only, not the close and start
	if err := rex.Close(ctx, r, id); err != nil {
		return err
	}
	_, err = Start(ctx, r, Run(p, checkout, false, nil))
	return err
}

func logOf(p plan.Plan) (string, error) {
	q, err := plan.Load(filepath.Dir(p.Path), p.Path)
	return q.Section("Log"), err
}
