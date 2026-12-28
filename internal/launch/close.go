package launch

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/hionay/underway/internal/config"
	"github.com/hionay/underway/internal/panes"
	"github.com/hionay/underway/internal/plan"
	"github.com/hionay/underway/internal/run"
)

// Step is one close-ritual step: Cmd is shown before Run runs it.
type Step struct {
	Cmd string
	Run func(ctx context.Context) error
}

// CloseSteps lists the close ritual for p, leaving out steps with nothing to do.
// merged reports p's PRs as landed: each MERGED or CLOSED, at least one MERGED; setting done is refused without it.
// A plan with no PRs ignores merged: its worktree branch must be on origin's default branch instead.
// No step forces, except the -D of a no-PR plan, which onOrigin guards: a dirty worktree or an unpushed branch fails and is reported.
func CloseSteps(ctx context.Context, r run.Runner, p plan.Plan, checkout string, ids map[string]string, merged bool) ([]Step, error) {
	var steps []Step
	if p.Status != "done" && p.Status != "dropped" { // a dropped plan only needs its worktree, branch and pane cleaned up
		if len(p.PRs) == 0 {
			if err := onOrigin(ctx, r, checkout, p.Slug); err != nil {
				return nil, err
			}
		} else if !merged {
			return nil, fmt.Errorf("%s: finish needs every PR merged or closed, and one merged (drop a plan with nothing merged)", p.Slug)
		}
		steps = append(steps, Step{"set status: done in " + p.Rel, func(context.Context) error { return plan.SetStatus(p.Path, "done") }})
	}
	gitIn := func(dir string, args ...string) Step {
		args = append([]string{"-C", dir}, args...)
		return Step{"git " + strings.Join(args, " "), func(ctx context.Context) error {
			_, err := r.Output(ctx, "git", args...)
			return err
		}}
	}
	git := func(args ...string) Step { return gitIn(checkout, args...) }
	// Commit just this plan file in the plans repo; an empty commit would fail and stop the checklist.
	root := filepath.Dir(filepath.Dir(p.Path)) // root/<project>/<slug>.md
	if _, err := r.Output(ctx, "git", "-C", root, "rev-parse", "--is-inside-work-tree"); err == nil {
		out, err := r.Output(ctx, "git", "-C", root, "status", "--porcelain", "--", p.Rel)
		if len(steps) > 0 || (err == nil && len(strings.TrimSpace(string(out))) > 0) {
			steps = append(steps, gitIn(root, "add", "--", p.Rel),
				gitIn(root, "commit", "-m", "chore("+filepath.Base(filepath.Dir(p.Path))+"): close "+p.Slug, "--", p.Rel))
		}
	}
	if exists(Worktree(checkout, p.Slug)) {
		steps = append(steps, git("worktree", "remove", filepath.Join(".claude", "worktrees", p.Slug)))
	}
	branch := Branch(p.Slug)
	if _, err := r.Output(ctx, "git", "-C", checkout, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); err == nil {
		if len(p.PRs) == 0 { // local main is behind origin, so -d would refuse; onOrigin guards the -D
			steps = append(steps, Step{"git -C " + checkout + " branch -D " + branch, func(ctx context.Context) error {
				if err := onOrigin(ctx, r, checkout, p.Slug); err != nil {
					return err
				}
				_, err := r.Output(ctx, "git", "-C", checkout, "branch", "-D", branch)
				return err
			}})
		} else {
			steps = append(steps, git("branch", "-d", branch))
		}
	}
	if id, _, ok := PaneOf(ids, p); ok {
		steps = append(steps, Step{"close pane " + id, func(ctx context.Context) error { return panes.Close(ctx, r, id) }})
	}
	return steps, nil
}

// Leftovers names what setting p's status alone leaves behind. It runs on every draw, so it
// doesn't ask git: a branch left without its worktree isn't listed.
func Leftovers(p plan.Plan, checkout string, ids map[string]string) []string {
	var left []string
	if checkout != "" && exists(Worktree(checkout, p.Slug)) {
		left = append(left, "worktree")
	}
	if _, _, ok := PaneOf(ids, p); ok {
		left = append(left, "pane")
	}
	return left
}

// onOrigin checks that the worktree branch of slug is on origin's default branch (a plan pushed without a PR).
func onOrigin(ctx context.Context, r run.Runner, checkout, slug string) error {
	branch := Branch(slug)
	ok := func(args ...string) bool {
		_, err := r.Output(ctx, "git", append([]string{"-C", checkout}, args...)...)
		return err == nil
	}
	if !ok("rev-parse", "--verify", "--quiet", "refs/heads/"+branch) {
		return fmt.Errorf("%s: no PRs and no %s branch to check; press d to only set it done", slug, branch)
	}
	fctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, _ = r.Output(fctx, "git", "-C", checkout, "fetch", "--quiet", "origin") // offline: the cached ref does
	if !ok("rev-parse", "--verify", "--quiet", "origin/HEAD") {
		return fmt.Errorf("%s: no origin/HEAD to check against (git remote set-head origin -a)", slug)
	}
	if !ok("merge-base", "--is-ancestor", branch, "origin/HEAD") {
		return fmt.Errorf("%s: %s has commits not on origin/HEAD, push them first", slug, branch)
	}
	return nil
}

// handoverMark starts the Log line a handover waits for. Any other line can come from an agent
// that is still working through what was queued before the prompt.
const handoverMark = "HANDOVER:"

const handoverPrompt = "Handover: run `underway log \"%s\" \"" + handoverMark + " <what is done>. <what is left>\"`, then stop. A fresh session continues from that line."

// Handover sends the handover prompt to p's pane, waits for a new HANDOVER: line in p's Log,
// closes the pane and starts the continue launch in a new one, under the agent the pane runs.
// ctx bounds the wait; on timeout the pane is left open.
func Handover(ctx context.Context, r run.Runner, p plan.Plan, checkout string, agents map[string]config.Agent, poll time.Duration) error {
	if !exists(Worktree(checkout, p.Slug)) { // without one, Run would start a fresh implement, not a continue
		return fmt.Errorf("handover: %s has no worktree to continue in", p.Slug)
	}
	id, name, err := pane(ctx, r, "handover", p)
	if err != nil {
		return err
	}
	ag, ok := agents[name]
	if !ok {
		return fmt.Errorf("handover: %s runs under %s, which is not in the config", p.Slug, name)
	}
	before, err := handovers(p)
	if err != nil {
		return err
	}
	if err := panes.Send(ctx, r, id, fmt.Sprintf(handoverPrompt, p.Path)); err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("handover: no "+handoverMark+" line in %s yet, pane left open", p.Rel)
		case <-time.After(poll):
		}
		if now, err := handovers(p); err == nil && now > before { // a read error (file mid-write) retries next poll
			break
		}
	}
	ctx = context.WithoutCancel(ctx) // the deadline bounds the wait only, not the close and start
	if err := panes.Close(ctx, r, id); err != nil {
		return err
	}
	time.Sleep(min(poll, 500*time.Millisecond)) // Rex resizes underway's pane after the close, and the split goes by its size
	_, err = Start(ctx, r, Run(p, checkout, ag, false, nil))
	return err
}

// handovers counts the handover marks in p's Log as it is on disk.
func handovers(p plan.Plan) (int, error) {
	q, err := plan.Load(filepath.Dir(p.Path), p.Path)
	return strings.Count(q.Section("Log"), handoverMark), err
}
