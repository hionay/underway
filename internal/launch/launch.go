// Package launch decides whether a plan may run and builds the claude command lines.
package launch

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/hionay/underway/internal/config"
	"github.com/hionay/underway/internal/gitx"
	"github.com/hionay/underway/internal/panes"
	"github.com/hionay/underway/internal/plan"
	"github.com/hionay/underway/internal/run"
	"github.com/hionay/underway/internal/transcript"
	"github.com/hionay/underway/skills"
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
func Preflight(p plan.Plan, siblings []plan.Plan, origin string, ids map[string]string) error {
	if _, _, ok := PaneOf(ids, p); ok {
		return fmt.Errorf("%s already has a pane, press a to focus it", p.Slug)
	}
	if p.Status != "ready" && p.Status != "active" {
		return fmt.Errorf("%s is %s: run needs ready or active", p.Slug, p.Status)
	}
	status := map[string]string{}
	for _, s := range siblings {
		status[s.Slug] = s.Status
	}
	if err := blocked(p, status); err != nil {
		return err
	}
	if origin == "" || origin != p.Repo {
		return fmt.Errorf("checkout origin is %q, plan repo is %q", origin, p.Repo)
	}
	return nil
}

// blocked returns the first of p's blockers that is not done; status is by slug, p's project only.
func blocked(p plan.Plan, status map[string]string) error {
	for _, b := range p.BlockedBy {
		if status[b] != "done" {
			return fmt.Errorf("%s is blocked by %s (%s)", p.Slug, b, cmp.Or(status[b], "missing"))
		}
	}
	return nil
}

// Running counts the plans of ps that have a pane in ids; action panes do not count.
func Running(ps []plan.Plan, ids map[string]string) int {
	n := 0
	for _, p := range ps {
		if _, _, ok := PaneOf(ids, p); ok {
			n++
		}
	}
	return n
}

// Next picks the plan auto-run starts, with its checkout: the first of all (done plans included)
// that is ready, unblocked, has an existing saved checkout, no worktree, no pane and is not in skip.
// False when none qualifies or limit plan panes are already open. Check still has to pass.
func Next(all []plan.Plan, ids, checkouts map[string]string, limit int, skip map[string]bool) (plan.Plan, string, bool) {
	if Running(all, ids) >= limit {
		return plan.Plan{}, "", false
	}
	status := map[string]map[string]string{} // project -> slug -> status
	for _, p := range all {
		if status[p.Project] == nil {
			status[p.Project] = map[string]string{}
		}
		status[p.Project][p.Slug] = p.Status
	}
	for _, p := range all {
		co := checkouts[p.Project]
		if p.Status != "ready" || skip[p.Rel] || co == "" || !exists(co) || exists(Worktree(co, p.Slug)) || blocked(p, status[p.Project]) != nil {
			continue
		}
		if _, _, ok := PaneOf(ids, p); ok {
			continue
		}
		return p, co, true
	}
	return plan.Plan{}, "", false
}

// implement starts a run and a continue alike: the skill reads the Log to tell which.
const implement = "/plan-implement "

// Branch is the branch of the plan's worktree, the one `claude -w <slug>` makes.
func Branch(slug string) string { return "worktree-" + slug }

// AddWorktree makes the plan's worktree the way `claude -w` does, for agents that cannot:
// branch worktree-<slug> from the remote default branch, or from HEAD without one.
// It does nothing when the worktree exists.
func AddWorktree(ctx context.Context, r run.Runner, checkout, slug string) error {
	if exists(Worktree(checkout, slug)) {
		return nil
	}
	fctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, _ = r.Output(fctx, "git", "-C", checkout, "fetch", "--quiet", "origin") // offline: the cached ref does
	base := "HEAD"
	if _, err := r.Output(ctx, "git", "-C", checkout, "rev-parse", "--verify", "--quiet", "origin/HEAD"); err == nil {
		base = "origin/HEAD"
	}
	path := filepath.Join(".claude", "worktrees", slug)
	args := []string{"-C", checkout, "worktree", "add", "--no-track", "-b", Branch(slug), path, base} // tracking main, a plain push could go there
	if _, err := r.Output(ctx, "git", "-C", checkout, "rev-parse", "--verify", "--quiet", "refs/heads/"+Branch(slug)); err == nil {
		args = []string{"-C", checkout, "worktree", "add", path, Branch(slug)} // branch kept after the worktree was removed
	}
	_, err := r.Output(ctx, "git", args...)
	return err
}

// implementPrompt is the plan-implement skill for agents without skills: front matter dropped, $ARGUMENTS the plan path.
func implementPrompt(path string) string {
	b, err := skills.FS.ReadFile("plan-implement/SKILL.md")
	if err != nil {
		panic(err) // embedded
	}
	_, body, ok := strings.Cut(strings.TrimPrefix(string(b), "---\n"), "\n---\n")
	if !ok {
		panic("plan-implement/SKILL.md has no front matter") // embedded
	}
	return strings.ReplaceAll(strings.TrimSpace(body), "$ARGUMENTS", path)
}

// Run builds the run or continue start under ag: continue when the worktree exists.
// Other agents have no -w and no skill: the caller ran AddWorktree and they get the skill text as the prompt.
func Run(p plan.Plan, checkout string, ag config.Agent, bg bool, extra []string) Target {
	wt := Worktree(checkout, p.Slug)
	if ag.Name != config.Claude {
		argv := append(slices.Clone(ag.Cmd), implementPrompt(p.Path))
		return Target{Dir: wt, Label: p.Label() + "@" + ag.Name, Argv: append(argv, extra...)}
	}
	t := Target{Dir: checkout, Label: p.Label(), Bg: bg}
	cmd := slices.Clone(ag.Cmd)
	switch {
	case exists(wt):
		t.Dir = wt
		t.Argv = append(cmd, implement+p.Path)
		if bg {
			t.Argv = append(cmd, "--bg", implement+p.Path)
		}
	case bg:
		t.Argv = append(cmd, "--bg", "-w", p.Slug, implement+p.Path)
	default:
		t.Argv = append(cmd, implement+p.Path, "-w", p.Slug)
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
	if err := Preflight(p, siblings, origin, ids); err != nil {
		return err // a plan that fails preflight is left as it was
	}
	if id := background(ctx, r, Worktree(checkout, p.Slug)); id != "" {
		return fmt.Errorf("%s is already running in the background: claude attach %s", p.Slug, id)
	}
	if !fill {
		return nil
	}
	return plan.SetRepo(p.Path, origin)
}

// background is the id of a `claude --bg` session still at work in dir, "" when there is none
// or claude can't tell (missing, or too old for `agents --json`). Such a run has no pane.
func background(ctx context.Context, r run.Runner, dir string) string {
	real, err := filepath.EvalSymlinks(dir) // claude reports resolved paths
	if err != nil {
		return "" // no worktree yet
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := r.Output(ctx, "claude", "agents", "--json")
	if err != nil {
		return ""
	}
	var ss []struct{ ID, Cwd, Kind, State string }
	if json.Unmarshal(out, &ss) != nil {
		return ""
	}
	for _, s := range ss {
		if s.Kind == "background" && s.Cwd == real && !slices.Contains([]string{"done", "failed", "stopped"}, s.State) {
			return s.ID
		}
	}
	return ""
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
	if ag.Name == config.Claude { // marks the transcript, which is not the plan's session
		t.Argv = append(t.Argv, "--session-id", transcript.ActionID())
	}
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

// Answer records the answer to p's ASK in its Log, then sends it into p's pane. The Log comes
// first: the file is the state, and a failed send must not lose the answer. sent is false with
// no error when there is no pane to send to.
func Answer(ctx context.Context, r run.Runner, p plan.Plan, text string, now time.Time) (sent bool, err error) {
	text = strings.Join(strings.Fields(text), " ") // one Log line, and one Enter in the pane
	if err := plan.AppendLog(p.Path, now, "ANSWER: "+text); err != nil {
		return false, err
	}
	if !panes.Available() {
		return false, nil
	}
	ids, err := panes.Blocks(ctx, r)
	if err == nil {
		id, _, ok := PaneOf(ids, p)
		if !ok {
			return false, nil
		}
		err = panes.Send(ctx, r, id, "Answer to your ASK, already in the plan's Log as ANSWER: "+text)
	}
	if err != nil {
		return false, fmt.Errorf("answer is in the Log, but not sent: %w", err)
	}
	return true, nil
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
