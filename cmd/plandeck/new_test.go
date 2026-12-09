package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hionay/plandeck/internal/run"
)

var notRepo = &run.Fake{Fn: func(string, []string) ([]byte, error) {
	return nil, errors.New("git: fatal: not a git repository (or any of the parent directories): .git")
}}

// mkdir makes and returns a folder under a fresh temp dir, resolved like os.Getwd sees it after chdir.
func mkdir(t *testing.T, name string) string {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir()) // macOS: /var -> /private/var
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(base, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func readPlan(t *testing.T, out, want string) string {
	t.Helper()
	if strings.TrimSpace(out) != want {
		t.Fatalf("printed %q, want %q", out, want)
	}
	b, err := os.ReadFile(want)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestNewInRepo(t *testing.T) {
	root := t.TempDir()
	f := &run.Fake{Fn: func(_ string, args []string) ([]byte, error) {
		if args[0] == "rev-parse" {
			return []byte("/src/api/.git\n"), nil
		}
		return []byte("git@github.com:o/api.git\n"), nil
	}}
	var b strings.Builder
	if err := newPlan(context.Background(), &b, f, root, []string{"fix-x", "Fix", "x"}); err != nil {
		t.Fatal(err)
	}
	got := readPlan(t, b.String(), filepath.Join(root, "api", "fix-x.md"))
	if !strings.Contains(got, "repo: o/api\n") || !strings.Contains(got, "# Fix x\n") {
		t.Errorf("got %q", got)
	}
}

func TestNewOutsideRepo(t *testing.T) {
	t.Chdir(mkdir(t, "todo"))
	root := t.TempDir()
	var b strings.Builder
	f := &run.Fake{Fn: notRepo.Fn}
	if err := newPlan(context.Background(), &b, f, root, []string{"mvp", "Todo", "app"}); err != nil {
		t.Fatal(err)
	}
	got := readPlan(t, b.String(), filepath.Join(root, "todo", "mvp.md"))
	if !strings.Contains(got, "repo: \n") || !strings.Contains(got, "# Todo app\n") {
		t.Errorf("got %q", got)
	}
	if calls := f.Calls(); !slices.Equal(calls, []string{"git rev-parse --path-format=absolute --git-common-dir"}) {
		t.Errorf("calls %q", calls)
	}
}

func TestNewSymlinkUsesTarget(t *testing.T) {
	target := mkdir(t, "todo-app")
	link := filepath.Join(t.TempDir(), "todo")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	t.Chdir(link)
	t.Setenv("PWD", link) // os.Getwd trusts $PWD when it matches, which is how a shell's symlinked cwd shows up
	root := t.TempDir()
	var b strings.Builder
	if err := newPlan(context.Background(), &b, notRepo, root, []string{"mvp"}); err != nil {
		t.Fatal(err)
	}
	readPlan(t, b.String(), filepath.Join(root, "todo-app", "mvp.md"))
}

func TestNewRefuses(t *testing.T) {
	inPlans := mkdir(t, "plans/todo")
	plans := filepath.Dir(inPlans)
	home := mkdir(t, "home")
	t.Setenv("HOME", home)
	cases := map[string]struct {
		dir string
		r   run.Runner
	}{
		"other git error": {mkdir(t, "x"), &run.Fake{Fn: func(string, []string) ([]byte, error) {
			return nil, errors.New("git: fatal: detected dubious ownership in repository")
		}}},
		"home":       {home, notRepo},
		"plans root": {plans, notRepo},
		"in plans":   {inPlans, notRepo},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Chdir(c.dir)
			if err := newPlan(context.Background(), &strings.Builder{}, c.r, plans, []string{"mvp"}); err == nil {
				t.Fatal("want error")
			}
			if m, _ := filepath.Glob(filepath.Join(plans, "*", "mvp.md")); len(m) > 0 {
				t.Errorf("wrote %v", m)
			}
		})
	}
}
