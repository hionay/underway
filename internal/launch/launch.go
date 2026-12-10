// Package launch decides whether a plan may run and builds the claude command lines.
package launch

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/hionay/plandeck/internal/config"
	"github.com/hionay/plandeck/internal/gitx"
	"github.com/hionay/plandeck/internal/plan"
	"github.com/hionay/plandeck/internal/panes"
	"github.com/hionay/plandeck/internal/run"
)

// Target is one claude start: argv run in Dir, in a pane labelled Label.
type Target struct {
	Dir, Label string
	Argv       []string
	Bg         bool // run detached with claude --bg, no pane
}

// Worktree is where `claude -w <slug>` puts the plan's worktree.
func Worktree(checkout, slug string) string {
	return filepath.Join(checkout, ".claude", "worktrees", slug)
}

func exists(dir string) bool {
	fi, err := os.Stat(dir)
	return err == nil && fi.IsDir()
}

// Preflight returns why p must not run, nil if it may. siblings are the plans of
// p's project, done ones included; ids are pane ids by label.
func Preflight(p plan.Plan, siblings []plan.Plan, origin string, hasWT bool, ids map[string]string) error {
	if _, _, ok := PaneOf(ids, p); ok {
		return fmt.Errorf("%s already has a pane, press a to focus it", p.Slug)
	}
	if p.Status != "ready" && !(p.Status == "active" && hasWT) {
		return fmt.Errorf("%s is %s: run needs ready, or active with a worktree", p.Slug, p.Status)
	}
	status := map[string]string{}
	for _, s := range siblings {
		status[s.Slug] = s.Status
	}
	for _, b := range p.BlockedBy {
		if status[b] != "done" {
			return fmt.Errorf("%s is blocked by %s (%s)", p.Slug, b, cmp.Or(status[b], "missing"))
		}
	}
	if origin == "" || origin != p.Repo {
		return fmt.Errorf("checkout origin is %q, plan repo is %q", origin, p.Repo)
	}
	return nil
}

// implement starts a run and a continue alike: the skill reads the Log to tell which.
const implement = "/plan-implement "

// Run builds the run or continue start, mirroring pgo: continue when the worktree exists.
func Run(p plan.Plan, checkout string, bg bool, extra []string) Target {
	wt := Worktree(checkout, p.Slug)
	t := Target{Dir: checkout, Label: p.Label(), Bg: bg}
	switch {
	case exists(wt):
		t.Dir = wt
		t.Argv = []string{"claude", implement + p.Path}
		if bg {
			t.Argv = []string{"claude", "--bg", t.Argv[1]}
		}
	case bg:
		t.Argv = []string{"claude", "--bg", "-w", p.Slug, implement + p.Path}
	default:
		t.Argv = []string{"claude", implement + p.Path, "-w", p.Slug}
	}
	t.Argv = append(t.Argv, extra...)
	return t
}

// Check runs Preflight with everything it needs read from disk, git and the pane backend.
func Check(ctx context.Context, r run.Runner, root string, p plan.Plan, checkout string) error {
	siblings, err := plan.List(root, p.Project, true)
	if err != nil {
		return err
	}
	ids := map[string]string{}
	if panes.Available() {
		if ids, err = panes.Blocks(ctx, r); err != nil {
			return err
		}
	}
	origin := gitx.Origin(ctx, r, checkout)
	fill := p.Repo == "" && origin != "" // a new project's first plan has no repo yet: the checkout it runs in names it
	if fill {
		p.Repo = origin
	}
	if err := Preflight(p, siblings, origin, exists(Worktree(checkout, p.Slug)), ids); err != nil || !fill {
		return err // a plan that fails preflight is left as it was
	}
	return plan.SetRepo(p.Path, origin)
}

// Action builds a new-pane action's start under agent ag: the plan's worktree if it has one, else the checkout.
// It fails when the action has no prompt for ag.
func Action(a config.Action, ag config.Agent, p plan.Plan, checkout string) (Target, error) {
	prompt, ok := a.PromptFor(ag.Name)
	if !ok {
		return Target{}, fmt.Errorf("%s has no %s prompt · tab switches back to claude", a.Name, ag.Name)
	}
	t := Target{Dir: checkout, Label: p.Label() + ":" + a.Name}
	if ag.Name != config.Claude {
		t.Label += "@" + ag.Name
	}
	if wt := Worktree(checkout, p.Slug); exists(wt) {
		t.Dir = wt
	}
	t.Argv = append([]string(nil), ag.Cmd...)
	if a.Effort != "" {
		t.Argv = append(t.Argv, "--effort", a.Effort)
	}
	if a.Model != "" && ag.Name == config.Claude { // model names differ between agents
		t.Argv = append(t.Argv, "--model", a.Model)
	}
	t.Argv = append(t.Argv, fill(prompt, p))
	return t, nil
}

// fill replaces {slug}, {path} and {plans} in an action's prompt.
func fill(s string, p plan.Plan) string {
	return strings.NewReplacer("{slug}", p.Slug, "{path}", p.Path, "{plans}", filepath.Dir(filepath.Dir(p.Path))).Replace(s)
}

// PaneOf finds p's pane among ids (ids by label) and the agent it runs: "<label>" is claude,
// "<label>@<agent>" another agent. Action panes ("<label>:review@agy") never match.
func PaneOf(ids map[string]string, p plan.Plan) (id, agent string, ok bool) {
	l := p.Label()
	if id, ok := ids[l]; ok {
		return id, config.Claude, true
	}
	for k, id := range ids {
		if name, found := strings.CutPrefix(k, l+"@"); found && name != "" && !strings.ContainsAny(name, ":/@") {
			return id, name, true
		}
	}
	return "", "", false
}

// Send runs an agent-pane action: the prompt for the pane's agent goes into the plan's pane.
func Send(ctx context.Context, r run.Runner, a config.Action, p plan.Plan) error {
	id, agent, err := pane(ctx, r, a.Name, p)
	if err != nil {
		return err
	}
	prompt, ok := a.PromptFor(agent)
	if !ok {
		return fmt.Errorf("%s has no %s prompt", a.Name, agent)
	}
	return panes.Send(ctx, r, id, fill(prompt, p))
}

// pane is the id and agent of p's pane; what names the caller in errors.
func pane(ctx context.Context, r run.Runner, what string, p plan.Plan) (id, agent string, err error) {
	if !panes.Available() {
		return "", "", errors.New(what + " needs Rex or tmux: it sends into the plan's pane")
	}
	ids, err := panes.Blocks(ctx, r)
	if err != nil {
		return "", "", err
	}
	id, agent, ok := PaneOf(ids, p)
	if !ok {
		return "", "", fmt.Errorf("%s: no pane labelled %s", what, p.Label())
	}
	return id, agent, nil
}

// Start runs t in a pane: a new labelled pane, or detached for Bg (returning claude's output).
// Outside Rex and tmux the caller suspends the TUI and runs t.Argv itself.
func Start(ctx context.Context, r run.Runner, t Target) (string, error) {
	if t.Bg {
		out, err := r.OutputIn(ctx, t.Dir, t.Argv[0], t.Argv[1:]...)
		return strings.TrimSpace(string(out)), err
	}
	return "", panes.Split(ctx, r, t.Dir, t.Label, t.Argv)
}
