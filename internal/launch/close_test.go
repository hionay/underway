package launch

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hionay/underway/internal/config"
	"github.com/hionay/underway/internal/plan"
	"github.com/hionay/underway/internal/run"
)

// gitRex runs git for real and only records rex calls.
type gitRex struct {
	run.Exec
	rex []string
}

func (g *gitRex) Output(ctx context.Context, name string, args ...string) ([]byte, error) {
	if name == "rex" {
		g.rex = append(g.rex, strings.Join(args, " "))
		return nil, nil
	}
	return g.Exec.Output(ctx, name, args...)
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// scratch makes a checkout with a worktree for slug s on branch worktree-s, and an active plan for it.
func scratch(t *testing.T) (co string, p plan.Plan) {
	for k, v := range map[string]string{"GIT_CONFIG_GLOBAL": os.DevNull, "GIT_CONFIG_NOSYSTEM": "1",
		"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@t", "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@t"} {
		t.Setenv(k, v)
	}
	co = t.TempDir()
	git(t, co, "init", "-q", "-b", "main")
	git(t, co, "commit", "-q", "--allow-empty", "-m", "init")
	git(t, co, "worktree", "add", "-q", "-b", "worktree-s", filepath.Join(".claude", "worktrees", "s"))

	root := t.TempDir()
	path := filepath.Join(root, "proj", "s.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("---\nstatus: active\nprs: [1]\n---\n# S\n\n## Log\n- 2026-12-01 start\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := plan.Load(root, path)
	if err != nil {
		t.Fatal(err)
	}
	return co, p
}

// closeAll runs steps until the first failure, as the checklist does; it returns the failed index or -1.
func closeAll(t *testing.T, steps []Step) int {
	for i, s := range steps {
		if err := s.Run(context.Background()); err != nil {
			t.Logf("step %d (%s): %v", i, s.Cmd, err)
			return i
		}
	}
	return -1
}

func branchExists(co string) bool {
	return exec.Command("git", "-C", co, "rev-parse", "--verify", "--quiet", "refs/heads/worktree-s").Run() == nil
}

func TestClose(t *testing.T) {
	t.Setenv("REX_BLOCK", "block:me")
	panes := map[string]string{"proj/s": "block:9"}
	ctx := context.Background()

	t.Run("merged", func(t *testing.T) {
		co, p := scratch(t)
		r := &gitRex{}
		steps, err := CloseSteps(ctx, r, p, co, panes, true)
		if err != nil {
			t.Fatal(err)
		}
		var cmds []string
		for _, s := range steps {
			cmds = append(cmds, s.Cmd)
		}
		want := []string{"set status: done in proj/s.md", "git -C " + co + " worktree remove .claude/worktrees/s", "git -C " + co + " branch -d worktree-s", "close pane block:9"}
		if !slices.Equal(cmds, want) {
			t.Fatalf("steps\n%q\nwant\n%q", cmds, want)
		}
		if i := closeAll(t, steps); i != -1 {
			t.Fatalf("failed at step %d", i)
		}
		if q, _ := plan.Load(filepath.Dir(p.Path), p.Path); q.Status != "done" {
			t.Errorf("status %s", q.Status)
		}
		if exists(Worktree(co, "s")) || branchExists(co) || !slices.Equal(r.rex, []string{"block close block:9"}) {
			t.Errorf("left behind: worktree %v branch %v rex %q", exists(Worktree(co, "s")), branchExists(co), r.rex)
		}
	})

	t.Run("dirty worktree stops at step 2", func(t *testing.T) {
		co, p := scratch(t)
		if err := os.WriteFile(filepath.Join(Worktree(co, "s"), "wip.txt"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		r := &gitRex{}
		steps, _ := CloseSteps(ctx, r, p, co, panes, true)
		if i := closeAll(t, steps); i != 1 {
			t.Fatalf("failed at %d, want 1", i)
		}
		if !exists(Worktree(co, "s")) || !branchExists(co) || len(r.rex) != 0 {
			t.Errorf("touched after failure: branch %v rex %q", branchExists(co), r.rex)
		}
	})

	t.Run("unmerged branch stops at step 3", func(t *testing.T) {
		co, p := scratch(t)
		git(t, Worktree(co, "s"), "commit", "-q", "--allow-empty", "-m", "work")
		r := &gitRex{}
		steps, _ := CloseSteps(ctx, r, p, co, panes, true)
		if i := closeAll(t, steps); i != 2 {
			t.Fatalf("failed at %d, want 2", i)
		}
		if !branchExists(co) || len(r.rex) != 0 {
			t.Errorf("touched after failure: branch %v rex %q", branchExists(co), r.rex)
		}
	})

	t.Run("unmerged PRs refused", func(t *testing.T) {
		co, p := scratch(t)
		if _, err := CloseSteps(ctx, &gitRex{}, p, co, panes, false); err == nil || !strings.Contains(err.Error(), "merged or closed") {
			t.Errorf("got %v", err)
		}
	})

	t.Run("no PRs", func(t *testing.T) {
		// withOrigin gives co a bare origin with main pushed; the plan has no PRs.
		withOrigin := func(t *testing.T) (string, plan.Plan) {
			co, p := scratch(t)
			p.PRs = nil
			bare := t.TempDir()
			git(t, bare, "init", "-q", "--bare", "-b", "main")
			git(t, co, "remote", "add", "origin", bare)
			git(t, co, "push", "-q", "origin", "main")
			git(t, co, "remote", "set-head", "origin", "main")
			return co, p
		}
		cmds := func(steps []Step) (c []string) {
			for _, s := range steps {
				c = append(c, s.Cmd)
			}
			return
		}

		t.Run("pushed", func(t *testing.T) {
			co, p := withOrigin(t)
			git(t, Worktree(co, "s"), "commit", "-q", "--allow-empty", "-m", "work")
			git(t, Worktree(co, "s"), "push", "-q", "origin", "HEAD:main")
			steps, err := CloseSteps(ctx, &gitRex{}, p, co, panes, false)
			if err != nil {
				t.Fatal(err)
			}
			want := []string{"set status: done in proj/s.md", "git -C " + co + " worktree remove .claude/worktrees/s", "git -C " + co + " branch -D worktree-s", "close pane block:9"}
			if got := cmds(steps); !slices.Equal(got, want) {
				t.Fatalf("steps\n%q\nwant\n%q", got, want)
			}
			if i := closeAll(t, steps); i != -1 || branchExists(co) {
				t.Fatalf("failed at %d, branch left %v", i, branchExists(co))
			}
			if q, _ := plan.Load(filepath.Dir(p.Path), p.Path); q.Status != "done" {
				t.Errorf("status %s", q.Status)
			}
		})

		t.Run("unpushed", func(t *testing.T) {
			co, p := withOrigin(t)
			git(t, Worktree(co, "s"), "commit", "-q", "--allow-empty", "-m", "work")
			if _, err := CloseSteps(ctx, &gitRex{}, p, co, panes, false); err == nil || !strings.Contains(err.Error(), "not on origin/HEAD") {
				t.Errorf("got %v", err)
			}
		})

		t.Run("no branch", func(t *testing.T) {
			co, p := withOrigin(t)
			git(t, co, "worktree", "remove", filepath.Join(".claude", "worktrees", "s"))
			git(t, co, "branch", "-d", "worktree-s")
			if _, err := CloseSteps(ctx, &gitRex{}, p, co, panes, false); err == nil || !strings.Contains(err.Error(), "no worktree-s branch") {
				t.Errorf("got %v", err)
			}
		})

		t.Run("no origin", func(t *testing.T) {
			co, p := scratch(t)
			p.PRs = nil
			if _, err := CloseSteps(ctx, &gitRex{}, p, co, panes, false); err == nil || !strings.Contains(err.Error(), "no origin/HEAD") {
				t.Errorf("got %v", err)
			}
		})

		t.Run("dropped and unpushed keeps the branch", func(t *testing.T) {
			co, p := withOrigin(t)
			p.Status = "dropped"
			git(t, Worktree(co, "s"), "commit", "-q", "--allow-empty", "-m", "work")
			steps, err := CloseSteps(ctx, &gitRex{}, p, co, panes, false)
			if err != nil {
				t.Fatal(err)
			}
			if i := closeAll(t, steps); i != 1 || !branchExists(co) { // the worktree goes (clean), the branch step refuses
				t.Errorf("failed at %d, branch left %v", i, branchExists(co))
			}
		})
	})

	t.Run("dropped cleans up without merged PRs", func(t *testing.T) {
		co, p := scratch(t)
		p.Status = "dropped"
		r := &gitRex{}
		steps, err := CloseSteps(ctx, r, p, co, panes, false)
		if err != nil {
			t.Fatal(err)
		}
		if i := closeAll(t, steps); i != -1 || len(steps) != 3 {
			t.Fatalf("%d steps, failed at %d", len(steps), i)
		}
		if q, _ := plan.Load(filepath.Dir(p.Path), p.Path); q.Status != "active" { // the file is untouched; p.Status was set in memory only
			t.Errorf("status %s", q.Status)
		}
	})

	t.Run("Check fills an empty repo from the checkout", func(t *testing.T) {
		t.Setenv("REX_BLOCK", "") // Check would ask Rex for panes
		co, p := scratch(t)
		git(t, co, "remote", "add", "origin", "https://github.com/o/r.git")
		root := filepath.Dir(filepath.Dir(p.Path))
		if err := Check(ctx, &gitRex{}, root, p, co); err != nil {
			t.Fatal(err)
		}
		if q, _ := plan.Load(root, p.Path); q.Repo != "o/r" {
			t.Errorf("repo %q", q.Repo)
		}
		draft, err := plan.Create(root, "proj", "d", "D", "", "", time.Now())
		if err != nil {
			t.Fatal(err)
		}
		d, _ := plan.Load(root, draft)
		if err := Check(ctx, &gitRex{}, root, d, co); err == nil {
			t.Fatal("draft passed preflight")
		}
		if q, _ := plan.Load(root, draft); q.Repo != "" {
			t.Errorf("draft that failed preflight got repo %q", q.Repo)
		}
	})

	t.Run("already done, nothing left", func(t *testing.T) {
		co, p := scratch(t)
		git(t, co, "worktree", "remove", filepath.Join(".claude", "worktrees", "s"))
		git(t, co, "branch", "-d", "worktree-s")
		p.Status = "done"
		if steps, err := CloseSteps(ctx, &gitRex{}, p, co, nil, false); err != nil || len(steps) != 0 {
			t.Errorf("got %d steps, %v", len(steps), err)
		}
	})
}

func TestCloseCommitsPlan(t *testing.T) {
	ctx := context.Background()
	cmds := func(steps []Step) (c []string) {
		for _, s := range steps {
			c = append(c, s.Cmd)
		}
		return
	}
	last := func(root string) string {
		out, _ := exec.Command("git", "-C", root, "log", "-1", "--format=%s", "--name-only").Output()
		return strings.TrimSpace(string(out))
	}

	t.Run("status step present: commits only this file", func(t *testing.T) {
		co, p := scratch(t)
		root := filepath.Dir(filepath.Dir(p.Path))
		git(t, root, "init", "-q", "-b", "main")
		if err := os.WriteFile(filepath.Join(root, "other.md"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		steps, err := CloseSteps(ctx, &gitRex{}, p, co, nil, true)
		if err != nil {
			t.Fatal(err)
		}
		got := cmds(steps)
		if len(got) < 3 || !strings.HasSuffix(got[1], "add -- proj/s.md") || !strings.Contains(got[2], "commit -m chore(proj): close s -- proj/s.md") {
			t.Fatalf("steps %q", got)
		}
		if i := closeAll(t, steps); i != -1 {
			t.Fatalf("failed at %d", i)
		}
		if l := last(root); l != "chore(proj): close s\n\nproj/s.md" {
			t.Errorf("last commit %q", l)
		}
	})

	t.Run("dropped and clean: no commit steps", func(t *testing.T) {
		co, p := scratch(t)
		root := filepath.Dir(filepath.Dir(p.Path))
		git(t, root, "init", "-q", "-b", "main")
		git(t, root, "add", ".")
		git(t, root, "commit", "-q", "-m", "init")
		p.Status = "dropped"
		steps, _ := CloseSteps(ctx, &gitRex{}, p, co, nil, false)
		for _, c := range cmds(steps) {
			if strings.Contains(c, " commit -m ") || strings.Contains(c, " add -- ") {
				t.Errorf("unexpected %q", c)
			}
		}
	})

	t.Run("dropped and modified: commits", func(t *testing.T) {
		co, p := scratch(t)
		root := filepath.Dir(filepath.Dir(p.Path))
		git(t, root, "init", "-q", "-b", "main")
		p.Status = "dropped"
		steps, _ := CloseSteps(ctx, &gitRex{}, p, co, nil, false)
		if i := closeAll(t, steps); i != -1 {
			t.Fatalf("failed at %d", i)
		}
		if l := last(root); !strings.HasPrefix(l, "chore(proj): close s") {
			t.Errorf("last commit %q", l)
		}
	})
}

func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(string(out))
}

func TestAddWorktree(t *testing.T) {
	co, _ := scratch(t) // also sets the git env
	ctx := context.Background()
	wt := Worktree(co, "n")
	for i, step := range []func(){nil, nil, func() { git(t, co, "worktree", "remove", filepath.Join(".claude", "worktrees", "n")) }} {
		if step != nil {
			step()
		}
		if err := AddWorktree(ctx, run.Exec{}, co, "n"); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
		if got := gitOut(t, wt, "branch", "--show-current"); got != "worktree-n" {
			t.Fatalf("call %d: branch %q", i, got)
		}
	}

	// With a remote, the branch starts at its default branch, not at an unpushed local commit.
	bare := t.TempDir()
	git(t, bare, "init", "-q", "--bare", "-b", "main")
	git(t, co, "remote", "add", "origin", bare)
	git(t, co, "push", "-q", "origin", "main")
	git(t, co, "remote", "set-head", "origin", "main")
	git(t, co, "commit", "-q", "--allow-empty", "-m", "local only")
	if err := AddWorktree(ctx, run.Exec{}, co, "m"); err != nil {
		t.Fatal(err)
	}
	if got, want := gitOut(t, Worktree(co, "m"), "rev-parse", "HEAD"), gitOut(t, co, "rev-parse", "origin/main"); got != want {
		t.Errorf("based on %s, want origin/main %s", got, want)
	}
	// No upstream: with push.default = upstream a plain `git push` would go to main.
	if out, err := exec.Command("git", "-C", co, "config", "branch.worktree-m.merge").Output(); err == nil {
		t.Errorf("worktree-m tracks %s", out)
	}
}

func TestHandover(t *testing.T) {
	t.Setenv("REX_BLOCK", "block:me")
	co, p := scratch(t)
	wt := Worktree(co, "s")
	agent := func(line string) *run.Fake {
		return &run.Fake{Fn: func(name string, args []string) ([]byte, error) {
			switch {
			case name == "rex" && args[1] == "ls":
				return []byte(`{"blocks":[{"block_id":"block:9","label":"proj/s"}]}`), nil
			case name == "rex" && args[1] == "send" && line != "":
				return nil, plan.AppendLog(p.Path, time.Now(), line)
			}
			return nil, nil
		}}
	}

	claude := config.Agent{Name: "claude", Cmd: []string{"claude"}}
	agents := map[string]config.Agent{"claude": claude}
	r := agent("HANDOVER: done X. left Y")
	if err := Handover(context.Background(), r, p, co, agents, time.Millisecond); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"rex block ls --json",
		"rex block send -b block:9 -- Handover: run `underway log \"" + p.Path + "\" \"HANDOVER: <what is done>. <what is left>\"`, then stop. A fresh session continues from that line.",
		"rex block send-key -b block:9 enter",
		"rex block close block:9",
		"rex block call size",
		"rex split --split=right --cwd " + wt + " --label proj/s --json -- sh -c " + hold + " sh claude /plan-implement " + p.Path,
	}
	if got := r.Calls(); !slices.Equal(got, want) {
		t.Errorf("calls\n%q\nwant\n%q", got, want)
	}

	// No line, or a line that is not the handover: the agent may still be working, so its pane stays.
	for _, line := range []string{"", "ANSWER from the user: X. Going on."} {
		r = agent(line)
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		if err := Handover(ctx, r, p, co, agents, time.Millisecond); err == nil || !strings.Contains(err.Error(), "pane left open") {
			t.Errorf("line %q: got %v", line, err)
		}
		cancel()
		if n := len(r.Calls()); n != 3 {
			t.Errorf("line %q: acted without a handover line: %q", line, r.Calls())
		}
	}

	// A pane under another agent restarts under that agent.
	agy := config.Agent{Name: "agy", Cmd: []string{"agy", "-i"}}
	other := func(label string) *run.Fake {
		return &run.Fake{Fn: func(name string, args []string) ([]byte, error) {
			switch {
			case name == "rex" && args[1] == "ls":
				return []byte(`{"blocks":[{"block_id":"block:9","label":"` + label + `"}]}`), nil
			case name == "rex" && args[1] == "send":
				return nil, plan.AppendLog(p.Path, time.Now(), "HANDOVER: done "+label)
			}
			return nil, nil
		}}
	}
	r = other("proj/s@agy")
	if err := Handover(context.Background(), r, p, co, map[string]config.Agent{"claude": claude, "agy": agy}, time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if got := r.Calls()[5]; !strings.HasPrefix(got, "rex split --split=right --cwd "+wt+" --label proj/s@agy --json -- sh -c "+hold+" sh agy -i # Plan implement") {
		t.Errorf("agy restart: %.200s", got)
	}
	r = other("proj/s@gone")
	if err := Handover(context.Background(), r, p, co, agents, time.Millisecond); err == nil || !strings.Contains(err.Error(), "gone") {
		t.Errorf("unknown agent: %v", err)
	}
	for _, c := range r.Calls() {
		if strings.HasPrefix(c, "rex block send") {
			t.Errorf("sent to an agent not in the config: %q", c)
		}
	}

	git(t, co, "worktree", "remove", filepath.Join(".claude", "worktrees", "s"))
	r = agent("HANDOVER: x")
	if err := Handover(context.Background(), r, p, co, agents, time.Millisecond); err == nil || len(r.Calls()) != 0 {
		t.Errorf("no worktree: got %v, calls %q", err, r.Calls())
	}
}

// TestLeftovers: a worktree and a pane are what a plan leaves behind when only its status changes.
func TestLeftovers(t *testing.T) {
	co, p := scratch(t)
	pane := map[string]string{"proj/s": "block:9"}
	if got := Leftovers(p, co, pane); !slices.Equal(got, []string{"worktree", "pane"}) {
		t.Errorf("both: %q", got)
	}
	if got := Leftovers(p, co, nil); !slices.Equal(got, []string{"worktree"}) {
		t.Errorf("no pane: %q", got)
	}
	if got := Leftovers(p, "", nil); got != nil { // a project without a saved checkout
		t.Errorf("no checkout: %q", got)
	}
	git(t, co, "worktree", "remove", filepath.Join(".claude", "worktrees", "s"))
	if got := Leftovers(p, co, nil); got != nil {
		t.Errorf("cleaned up: %q", got)
	}
}
