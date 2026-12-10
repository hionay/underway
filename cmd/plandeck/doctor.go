package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"

	"github.com/hionay/plandeck/internal/config"
	"github.com/hionay/plandeck/internal/run"
	"github.com/hionay/plandeck/skills"
)

// doctor prints one line per check, "ok" or "FAIL" with the fix, and errors if any failed.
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
		panes = has("tmux", "-V")
	}
	report("rex or tmux", panes, "install Rex or tmux 3.0+; plandeck opens agent panes in them")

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
	report("skills", serr, "plandeck install-skills (add -f to overwrite your edits)")

	if _, err = os.Stat(cfgPath); errors.Is(err, fs.ErrNotExist) { // Load would create it; a check must not
		fmt.Fprintf(w, "ok    config: none yet, plandeck writes %s on first run\n", cfgPath)
	} else {
		_, err = config.Load(cfgPath)
		report("config", err, "fix the TOML in "+cfgPath)
	}
	if failed > 0 {
		return fmt.Errorf("%d check(s) failed", failed)
	}
	return nil
}

// filepathBase names a skill by its folder: .../<name>/SKILL.md.
func filepathBase(p string) string {
	p = strings.TrimSuffix(p, "/SKILL.md")
	return p[strings.LastIndex(p, "/")+1:]
}
