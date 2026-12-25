package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/hionay/underway/internal/run"
)

func TestDoctor(t *testing.T) {
	src := fstest.MapFS{"a/SKILL.md": {Data: []byte("a")}}
	dest := t.TempDir()
	t.Setenv("PLANS_DIR", t.TempDir())
	cfg := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(cfg, []byte("[projects]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	missing := map[string]bool{}
	r := &run.Fake{Fn: func(name string, _ []string) ([]byte, error) {
		if missing[name] {
			return nil, errors.New("not found")
		}
		return nil, nil
	}}
	var out bytes.Buffer

	// skill missing, everything else fine
	err := doctor(context.Background(), &out, r, src, dest, cfg)
	if err == nil || !strings.Contains(out.String(), "FAIL  skills") || strings.Contains(out.String(), "FAIL  git") {
		t.Fatalf("err=%v out:\n%s", err, out.String())
	}

	// all good
	if err := installSkills(&out, src, dest, nil); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := doctor(context.Background(), &out, r, src, dest, cfg); err != nil || strings.Contains(out.String(), "FAIL") {
		t.Fatalf("err=%v out:\n%s", err, out.String())
	}

	// a differing skill fails doctor
	if err := os.WriteFile(filepath.Join(dest, "a", "SKILL.md"), []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := doctor(context.Background(), &out, r, src, dest, cfg); err == nil || !strings.Contains(out.String(), "out of date: a") {
		t.Fatalf("differs: err=%v out:\n%s", err, out.String())
	}
	if err := installSkills(io.Discard, src, dest, []string{"-f"}); err != nil {
		t.Fatal(err)
	}

	// a bad config fails
	bad := filepath.Join(t.TempDir(), "bad.toml")
	if err := os.WriteFile(bad, []byte("[projects\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := doctor(context.Background(), &out, r, src, dest, bad); err == nil || !strings.Contains(out.String(), "FAIL  config") {
		t.Fatalf("bad config: err=%v out:\n%s", err, out.String())
	}

	// no config: ok, and doctor does not create it
	none := filepath.Join(t.TempDir(), "none.toml")
	out.Reset()
	if err := doctor(context.Background(), &out, r, src, dest, none); err != nil {
		t.Fatalf("no config: err=%v out:\n%s", err, out.String())
	}
	if _, err := os.Stat(none); err == nil {
		t.Error("doctor created the config")
	}

	// gh failing is named with its fix
	missing["gh"] = true
	out.Reset()
	if err := doctor(context.Background(), &out, r, src, dest, cfg); err == nil || !strings.Contains(out.String(), "gh auth login") {
		t.Fatalf("err=%v out:\n%s", err, out.String())
	}
	delete(missing, "gh")

	// either rex or tmux is enough for panes; neither fails
	missing["tmux"] = true
	out.Reset()
	if err := doctor(context.Background(), &out, r, src, dest, cfg); err != nil {
		t.Fatalf("rex only: err=%v out:\n%s", err, out.String())
	}
	delete(missing, "tmux")
	missing["rex"] = true
	out.Reset()
	if err := doctor(context.Background(), &out, r, src, dest, cfg); err != nil {
		t.Fatalf("tmux only: err=%v out:\n%s", err, out.String())
	}
	missing["tmux"] = true
	out.Reset()
	if err := doctor(context.Background(), &out, r, src, dest, cfg); err == nil || !strings.Contains(out.String(), "FAIL  rex or tmux") {
		t.Fatalf("no panes: err=%v out:\n%s", err, out.String())
	}
}

func TestTmuxVersion(t *testing.T) {
	for _, c := range []struct {
		in           string
		major, minor int
		ok           bool
	}{
		{"tmux 3.4\n", 3, 4, true},
		{"tmux 3.3a", 3, 3, true},
		{"tmux next-3.5", 3, 5, true},
		{"tmux 2.9", 2, 9, true},
		{"tmux master", 0, 0, false},
		{"", 0, 0, false},
	} {
		major, minor, ok := tmuxVersion(c.in)
		if major != c.major || minor != c.minor || ok != c.ok {
			t.Errorf("%q: got %d.%d %v", c.in, major, minor, ok)
		}
	}
}

func TestDoctorTmuxOld(t *testing.T) {
	t.Setenv("PLANS_DIR", t.TempDir())
	cfg := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(cfg, []byte("[projects]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ out, want string }{{"tmux 2.9", "tmux 2.9 is older than 3.0"}, {"tmux 3.4", ""}, {"tmux master", ""}} {
		r := &run.Fake{Fn: func(name string, _ []string) ([]byte, error) {
			switch name {
			case "rex":
				return nil, errors.New("not found")
			case "tmux":
				return []byte(c.out), nil
			}
			return nil, nil
		}}
		var out bytes.Buffer
		err := doctor(context.Background(), &out, r, fstest.MapFS{}, t.TempDir(), cfg)
		if c.want == "" && strings.Contains(out.String(), "FAIL  rex or tmux") {
			t.Errorf("%s: failed:\n%s", c.out, out.String())
		}
		if c.want != "" && (err == nil || !strings.Contains(out.String(), c.want)) {
			t.Errorf("%s: err=%v out:\n%s", c.out, err, out.String())
		}
	}
}

func TestDoctorProjectsAndPlansFolder(t *testing.T) {
	plans := t.TempDir()
	t.Setenv("PLANS_DIR", plans)
	good, sub, wt, file := t.TempDir(), t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "f")
	for _, d := range []string{good, wt} {
		if err := os.Mkdir(filepath.Join(d, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(t.TempDir(), "gone")
	cfg := filepath.Join(t.TempDir(), "config.toml")
	body := fmt.Sprintf("[projects]\ngood = %q\nsub = %q\ngone = %q\nfile = %q\nwt = %q\n", good, sub, missing, file, wt)
	if err := os.WriteFile(cfg, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	gitDir := map[string]string{
		good: filepath.Join(good, ".git"),
		sub:  filepath.Join(good, ".git"), // a subfolder of good's repo, no .git of its own
		wt:   filepath.Join(good, ".git"), // has a .git, but its common dir is another repo's: a linked worktree
	}
	notRepo := true
	r := &run.Fake{Fn: func(name string, args []string) ([]byte, error) {
		if name == "git" && len(args) > 3 && args[0] == "-C" {
			if args[2] == "rev-parse" && args[3] == "--is-inside-work-tree" {
				if notRepo {
					return nil, errors.New("not a git repository")
				}
				return []byte("true"), nil
			}
			return []byte(gitDir[args[1]]), nil
		}
		return nil, nil
	}}
	var out bytes.Buffer
	err := doctor(context.Background(), &out, r, fstest.MapFS{}, t.TempDir(), cfg)
	got := out.String()
	if err == nil {
		t.Fatalf("want failures:\n%s", got)
	}
	for _, want := range []string{"ok    project good\n", "FAIL  project sub:", "FAIL  project gone:", "FAIL  project file:", "FAIL  project wt:", "fix the path in " + cfg, "ok    plans folder: not a git repo, finish won't commit plan files"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Index(got, "project file") > strings.Index(got, "project good") || strings.Index(got, "project good") > strings.Index(got, "project sub") {
		t.Errorf("projects not in name order:\n%s", got)
	}

	notRepo = false
	out.Reset()
	_ = doctor(context.Background(), &out, r, fstest.MapFS{}, t.TempDir(), cfg)
	if !strings.Contains(out.String(), "ok    plans folder\n") {
		t.Errorf("git plans folder:\n%s", out.String())
	}

	t.Setenv("PLANS_DIR", filepath.Join(plans, "nope"))
	out.Reset()
	_ = doctor(context.Background(), &out, r, fstest.MapFS{}, t.TempDir(), cfg)
	if !strings.Contains(out.String(), "FAIL  plans folder") || !strings.Contains(out.String(), "fix: mkdir -p "+filepath.Join(plans, "nope")) {
		t.Errorf("missing plans folder:\n%s", out.String())
	}
}

func TestDoctorSelfCheck(t *testing.T) {
	t.Setenv("PLANS_DIR", t.TempDir())
	cfg := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(cfg, []byte("[projects]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		err  error
		want string // "" passes
	}{
		{"new build: usage error only", errors.New(`underway: usage: underway log <plan> <text...>`), ""},
		{"old build", errors.New(`underway: unknown command "log"`), `has no "log" command`},
		{"cannot start", &exec.Error{Name: "underway", Err: os.ErrPermission}, "can't run the underway on PATH"},
		{"missing", &exec.Error{Name: "underway", Err: exec.ErrNotFound}, "underway is not on PATH"},
	} {
		r := &run.Fake{Fn: func(name string, _ []string) ([]byte, error) {
			if name == "underway" {
				return nil, c.err
			}
			return nil, nil
		}}
		var out bytes.Buffer
		err := doctor(context.Background(), &out, r, fstest.MapFS{}, t.TempDir(), cfg)
		failed := strings.Contains(out.String(), "FAIL  underway on PATH")
		if c.want == "" && failed {
			t.Errorf("%s: failed:\n%s", c.name, out.String())
		}
		if c.want != "" && (err == nil || !strings.Contains(out.String(), c.want)) {
			t.Errorf("%s: err=%v out:\n%s", c.name, err, out.String())
		}
	}
}
