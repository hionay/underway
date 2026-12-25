package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/hionay/underway/internal/config"
	"github.com/hionay/underway/internal/gitx"
	"github.com/hionay/underway/internal/run"
	"github.com/hionay/underway/skills"
)

// doctor prints one line per check, "ok" or "FAIL" with the fix, and errors if any failed.
//
// The config checks that need a valid config (project paths, the plans folder) run only when it loaded.
func doctor(ctx context.Context, w io.Writer, r run.Runner, src fs.FS, skillsDest, cfgPath string) error {
	failed := 0
	report := func(name string, err error, fix string) {
		if err == nil {
			fmt.Fprintf(w, "ok    %s\n", name)
			return
		}
		failed++
		fmt.Fprintf(w, "FAIL  %s: %v\n      fix: %s\n", name, err, fix)
	}
	has := func(bin string, args ...string) error {
		_, err := r.Output(ctx, bin, args...)
		return err
	}
	report("git", has("git", "--version"), "install git")
	report("gh auth", has("gh", "auth", "status"), "gh auth login")
	report("claude", has("claude", "--version"), "install Claude Code and put claude on PATH")
	panes := has("rex", "--version")
	if panes != nil {
		panes = tmuxCheck(ctx, r)
	}
	report("rex or tmux", panes, "install Rex or tmux 3.0+; underway opens agent panes in them")

	report("underway on PATH", selfCheck(ctx, r), "rebuild and install it (go install github.com/hionay/underway/cmd/underway@latest, or brew upgrade underway); the skills call underway log and status")

	var serr error
	var bad []string
	ss, err := skills.Check(src, skillsDest)
	if err != nil {
		serr = err
	}
	for _, s := range ss {
		if s.Err != nil && serr == nil {
			serr = s.Err
		}
		if s.State != skills.Same {
			bad = append(bad, filepathBase(s.Path))
		}
	}
	if serr == nil && len(bad) > 0 {
		serr = errors.New("missing or out of date: " + strings.Join(bad, ", "))
	}
	report("skills", serr, "underway install-skills (add -f to overwrite your edits)")

	var cfg *config.Config
	if _, err = os.Stat(cfgPath); errors.Is(err, fs.ErrNotExist) { // Load would create it; a check must not
		fmt.Fprintf(w, "ok    config: none yet, underway writes %s on first run\n", cfgPath)
		cfg = &config.Config{}
	} else {
		cfg, err = config.Load(cfgPath)
		report("config", err, "fix the TOML in "+cfgPath)
	}
	if cfg != nil {
		names := make([]string, 0, len(cfg.Projects))
		for name := range cfg.Projects {
			names = append(names, name)
		}
		slices.Sort(names)
		for _, name := range names {
			dir := cfg.Projects[name]
			var perr error
			switch fi, err := os.Stat(dir); {
			case err != nil:
				perr = err
			case !fi.IsDir():
				perr = errors.New(dir + " is not a folder")
			case !gitx.IsMainCheckout(ctx, r, dir):
				perr = errors.New(dir + " is not a main git checkout (a subfolder, a linked worktree or not a repo)")
			}
			report("project "+name, perr, "fix the path in "+cfgPath+" or remove the entry")
		}
		root := cfg.Root()
		if fi, err := os.Stat(root); err != nil || !fi.IsDir() {
			if err == nil {
				err = errors.New(root + " is not a folder")
			}
			report("plans folder", err, "mkdir -p "+root)
		} else if has("git", "-C", root, "rev-parse", "--is-inside-work-tree") != nil {
			fmt.Fprintln(w, "ok    plans folder: not a git repo, finish won't commit plan files")
		} else {
			report("plans folder", nil, "")
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d check(s) failed", failed)
	}
	return nil
}

var tmuxVersionRE = regexp.MustCompile(`(\d+)\.(\d+)`)

// tmuxVersion parses the output of `tmux -V`: "tmux 3.4", "tmux 3.3a", "tmux next-3.5".
func tmuxVersion(out string) (major, minor int, ok bool) {
	m := tmuxVersionRE.FindStringSubmatch(out)
	if m == nil {
		return 0, 0, false
	}
	major, _ = strconv.Atoi(m[1])
	minor, _ = strconv.Atoi(m[2])
	return major, minor, true
}

// tmuxCheck fails when tmux is missing or older than 3.0. A version it can't parse
// (a "tmux master" build) passes: tmux ran, and guessing would be noise.
func tmuxCheck(ctx context.Context, r run.Runner) error {
	out, err := r.Output(ctx, "tmux", "-V")
	if err != nil {
		return err
	}
	if major, _, ok := tmuxVersion(string(out)); ok && major < 3 {
		return fmt.Errorf("%s is older than 3.0", strings.TrimSpace(string(out)))
	}
	return nil
}

// filepathBase names a skill by its folder: .../<name>/SKILL.md.
func filepathBase(p string) string {
	p = strings.TrimSuffix(p, "/SKILL.md")
	return p[strings.LastIndex(p, "/")+1:]
}

// selfCheck runs the underway found on PATH, the one the skills call, with no arguments to its
// newest commands: an older build answers `unknown command`, a missing one fails to start.
func selfCheck(ctx context.Context, r run.Runner) error {
	for _, cmd := range []string{"log", "status"} {
		_, err := r.Output(ctx, "underway", cmd)
		if err == nil {
			continue
		}
		if strings.Contains(err.Error(), "unknown command") {
			return fmt.Errorf("the underway on PATH has no %q command, it is older than this one", cmd)
		}
		if errors.Is(err, exec.ErrNotFound) {
			return errors.New("underway is not on PATH")
		}
		if _, ok := errors.AsType[*exec.Error](err); ok {
			return fmt.Errorf("can't run the underway on PATH: %w", err)
		}
	}
	return nil
}
