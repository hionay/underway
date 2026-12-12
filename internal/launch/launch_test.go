package launch

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/hionay/underway/internal/config"
	"github.com/hionay/underway/internal/plan"
	"github.com/hionay/underway/internal/run"
)

const path = "/plans/proj/s.md"

func fake(blocks string) *run.Fake {
	return &run.Fake{Fn: func(name string, args []string) ([]byte, error) {
		if name == "rex" && args[0] == "block" && args[1] == "ls" {
			return []byte(blocks), nil
		}
		if name == "claude" {
			return []byte("session abc\n"), nil
		}
		return nil, nil
	}}
}

func TestArgv(t *testing.T) {
	t.Setenv("REX_BLOCK", "block:me")
	co := t.TempDir()
	p := plan.Plan{Project: "proj", Slug: "s", Path: path}
	r := fake("")
	ctx := context.Background()
	claude := config.Agent{Name: "claude", Cmd: []string{"claude"}}
	agy := config.Agent{Name: "agy", Cmd: []string{"env", "X=1", "agy", "-i"}}
	review := config.Action{Key: "v", Name: "review", Where: config.NewPane, Prompt: "c {path}", Effort: "high", Model: "opus", Agents: map[string]string{"agy": "a {path}"}}
	act := func(a config.Action, ag config.Agent) Target {
		t.Helper()
		tg, err := Action(a, ag, p, co)
		if err != nil {
			t.Fatal(err)
		}
		return tg
	}

	for _, tc := range []struct {
		t    Target
		want string
	}{
		{Run(p, co, claude, false, nil), "rex split --cwd " + co + " --label proj/s --json -- sh -c " + hold + " sh claude /plan-implement " + path + " -w s"},
		{Run(p, co, claude, false, []string{"--model", "sonnet"}), "rex split --cwd " + co + " --label proj/s --json -- sh -c " + hold + " sh claude /plan-implement " + path + " -w s --model sonnet"},
		{Run(p, co, claude, true, nil), "(" + co + ") claude --bg -w s /plan-implement " + path},
		{act(config.Defaults[0], claude), "rex split --cwd " + co + " --label proj/s:write --json -- sh -c " + hold + " sh claude --effort medium /plan-write " + path},
		{act(review, agy), "rex split --cwd " + co + " --label proj/s:review@agy --json -- sh -c " + hold + " sh env X=1 agy -i --effort high a " + path},
		{act(review, claude), "rex split --cwd " + co + " --label proj/s:review --json -- sh -c " + hold + " sh claude --effort high --model opus c " + path},
	} {
		out, err := Start(ctx, r, tc.t)
		if err != nil {
			t.Fatal(err)
		}
		if tc.t.Bg && out != "session abc" {
			t.Errorf("bg output %q", out)
		}
		if got := r.Calls()[len(r.Calls())-1]; got != tc.want {
			t.Errorf("got  %s\nwant %s", got, tc.want)
		}
	}

	g := Run(p, co, agy, false, []string{"--x"})
	if g.Label != "proj/s@agy" || g.Dir != Worktree(co, "s") || g.Bg || !slices.Equal(g.Argv[:4], []string{"env", "X=1", "agy", "-i"}) || g.Argv[5] != "--x" || len(g.Argv) != 6 {
		t.Errorf("agy run: %+v", g)
	}
	for _, want := range []string{"# Plan implement", "Implement the plan `" + path + "`"} {
		if !strings.Contains(g.Argv[4], want) {
			t.Errorf("agy prompt lacks %q", want)
		}
	}
	if !strings.HasPrefix(g.Argv[4], "# Plan implement") || strings.Contains(g.Argv[4], "$ARGUMENTS") || strings.Contains(g.Argv[4], "disable-model-invocation") {
		t.Errorf("agy prompt head %q", g.Argv[4][:40])
	}

	// Argv elements, not just the joined line: the prompt is one argument.
	if got := Run(p, co, claude, false, nil).Argv; !slices.Equal(got, []string{"claude", "/plan-implement " + path, "-w", "s"}) {
		t.Errorf("fresh argv %q", got)
	}

	wt := Worktree(co, "s")
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}
	c := Run(p, co, claude, false, nil)
	if c.Dir != wt || !slices.Equal(c.Argv, []string{"claude", "/plan-implement " + path}) {
		t.Errorf("continue: dir %s argv %q", c.Dir, c.Argv)
	}
	if a := act(config.Defaults[0], claude); a.Dir != wt {
		t.Errorf("action in worktree: dir %s", a.Dir)
	}
	if _, err := Action(config.Defaults[0], agy, p, co); err == nil || err.Error() != "write has no agy prompt · tab switches back to claude" {
		t.Errorf("no agy prompt: %v", err)
	}
	if got := fill("/plan-retro {plans}", p); got != "/plan-retro /plans" {
		t.Errorf("{plans}: %q", got)
	}
}

func TestPreflight(t *testing.T) {
	ok := plan.Plan{Project: "proj", Slug: "s", Status: "ready", Repo: "o/r", BlockedBy: []string{"b"}}
	sib := []plan.Plan{{Slug: "b", Status: "done"}}
	if err := Preflight(ok, sib, "o/r", false, nil); err != nil {
		t.Fatalf("ready plan refused: %v", err)
	}
	active := ok
	active.Status = "active"
	if err := Preflight(active, sib, "o/r", true, nil); err != nil {
		t.Fatalf("active with worktree refused: %v", err)
	}
	for name, tc := range map[string]struct {
		p     plan.Plan
		sib   []plan.Plan
		repo  string
		wt    bool
		panes map[string]string
		want  string
	}{
		"draft":           {plan.Plan{Slug: "s", Status: "draft", Repo: "o/r"}, nil, "o/r", false, nil, "is draft"},
		"active no wt":    {active, sib, "o/r", false, nil, "is active"},
		"blocked":         {ok, []plan.Plan{{Slug: "b", Status: "active"}}, "o/r", false, nil, "blocked by b (active)"},
		"blocker missing": {ok, nil, "o/r", false, nil, "blocked by b (missing)"},
		"wrong repo":      {ok, sib, "x/y", false, nil, "origin"},
		"no repo":         {plan.Plan{Slug: "s", Status: "ready"}, nil, "", false, nil, "origin"},
		"running":         {ok, sib, "o/r", false, map[string]string{"proj/s": "block:1"}, "already has a pane"},
		"running agy":     {ok, sib, "o/r", false, map[string]string{"proj/s@agy": "block:1"}, "already has a pane"},
	} {
		err := Preflight(tc.p, tc.sib, tc.repo, tc.wt, tc.panes)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", name, err, tc.want)
		}
	}
}

func TestNext(t *testing.T) {
	co := t.TempDir()
	base := func() ([]plan.Plan, map[string]string, map[string]string, map[string]bool) {
		all := []plan.Plan{
			{Project: "proj", Slug: "b", Rel: "proj/b.md", Status: "done"},
			{Project: "proj", Slug: "s", Rel: "proj/s.md", Status: "ready", BlockedBy: []string{"b"}},
		}
		return all, map[string]string{}, map[string]string{"proj": co}, map[string]bool{}
	}
	all, ids, cos, skip := base()
	if p, got, ok := Next(all, ids, cos, 1, skip); !ok || p.Slug != "s" || got != co {
		t.Fatalf("base: got %s %s %v", p.Slug, got, ok)
	}
	for name, change := range map[string]func(all []plan.Plan, ids, cos map[string]string, skip map[string]bool){
		"draft":             func(all []plan.Plan, _, _ map[string]string, _ map[string]bool) { all[1].Status = "draft" },
		"blocker active":    func(all []plan.Plan, _, _ map[string]string, _ map[string]bool) { all[0].Status = "active" },
		"blocker missing":   func(all []plan.Plan, _, _ map[string]string, _ map[string]bool) { all[0].Slug = "c" },
		"no checkout saved": func(_ []plan.Plan, _, cos map[string]string, _ map[string]bool) { delete(cos, "proj") },
		"checkout missing":  func(_ []plan.Plan, _, cos map[string]string, _ map[string]bool) { cos["proj"] = co + "/gone" },
		"skipped":           func(_ []plan.Plan, _, _ map[string]string, skip map[string]bool) { skip["proj/s.md"] = true },
		"own pane":          func(_ []plan.Plan, ids, _ map[string]string, _ map[string]bool) { ids["proj/s"] = "block:1" },
		"own agy pane":      func(_ []plan.Plan, ids, _ map[string]string, _ map[string]bool) { ids["proj/s@agy"] = "block:1" },
		"cap reached":       func(_ []plan.Plan, ids, _ map[string]string, _ map[string]bool) { ids["proj/b"] = "block:1" },
	} {
		all, ids, cos, skip := base()
		change(all, ids, cos, skip)
		if p, _, ok := Next(all, ids, cos, 1, skip); ok {
			t.Errorf("%s: picked %s", name, p.Slug)
		}
	}

	all, ids, cos, skip = base()
	ids["proj/b:review"] = "block:1"
	if p, _, ok := Next(all, ids, cos, 1, skip); !ok || p.Slug != "s" {
		t.Errorf("action pane counted toward the cap: %s %v", p.Slug, ok)
	}

	if err := os.MkdirAll(Worktree(co, "s"), 0o755); err != nil {
		t.Fatal(err)
	}
	all, ids, cos, skip = base()
	if p, _, ok := Next(all, ids, cos, 1, skip); ok {
		t.Errorf("worktree exists: picked %s", p.Slug)
	}
}

func TestPaneOf(t *testing.T) {
	p := plan.Plan{Project: "proj", Slug: "s"}
	for _, tc := range []struct {
		key, agent string
		ok         bool
	}{
		{"proj/s", "claude", true},
		{"proj/s@agy", "agy", true},
		{"proj/s:review@agy", "", false},
		{"proj/s-2@agy", "", false},
		{"proj/s@", "", false},
		{"proj/s@a/b", "", false},
	} {
		id, agent, ok := PaneOf(map[string]string{tc.key: "b"}, p)
		if ok != tc.ok || agent != tc.agent || (ok && id != "b") {
			t.Errorf("%s: got %s %s %v", tc.key, id, agent, ok)
		}
	}
}

func TestSendAgent(t *testing.T) {
	t.Setenv("REX_BLOCK", "block:me")
	p := plan.Plan{Project: "proj", Slug: "s"}
	a := config.Action{Name: "steward", Where: config.AgentPane, Prompt: "/steward {slug}", Agents: map[string]string{"agy": "/x {slug}"}}
	r := fake(`{"blocks":[{"block_id":"block:9","label":"proj/s@agy"}]}`)
	if err := Send(context.Background(), r, a, p); err != nil {
		t.Fatal(err)
	}
	if got, want := r.Calls()[1], "rex block send -b block:9 --submit -- /x s"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	a.Agents = nil
	r = fake(`{"blocks":[{"block_id":"block:9","label":"proj/s@agy"}]}`)
	if err := Send(context.Background(), r, a, p); err == nil || err.Error() != "steward has no agy prompt" {
		t.Errorf("no agy prompt: %v", err)
	}
	if len(r.Calls()) != 1 {
		t.Errorf("sent without a prompt: %q", r.Calls())
	}
}

func TestSend(t *testing.T) {
	t.Setenv("REX_BLOCK", "block:me")
	a := config.Action{Name: "steward", Where: config.AgentPane, Prompt: "/steward {slug}"}
	p := plan.Plan{Project: "proj", Slug: "s"}
	r := fake(`{"blocks":[{"block_id":"block:9","label":"proj/s"}]}`)
	if err := Send(context.Background(), r, a, p); err != nil {
		t.Fatal(err)
	}
	if got, want := r.Calls()[1], "rex block send -b block:9 --submit -- /steward s"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}

	r = fake(`{"blocks":[{"block_id":"block:9","label":"other"}]}`)
	if err := Send(context.Background(), r, a, p); err == nil || !strings.Contains(err.Error(), "no pane") {
		t.Errorf("no pane: got %v", err)
	}
	if len(r.Calls()) != 1 {
		t.Errorf("sent without a pane: %q", r.Calls())
	}

	t.Setenv("REX_BLOCK", "")
	if err := Send(context.Background(), r, a, p); err == nil {
		t.Error("sent outside Rex")
	}
}

// hold mirrors rex's wrapper that keeps a pane open only when claude fails.
const hold = `"$@" || { printf '\nexited %d, press Enter to close' $?; read _; }`
