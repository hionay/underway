package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/hionay/underway/internal/gitx"
	"github.com/hionay/underway/internal/plan"
	"github.com/hionay/underway/internal/run"
)

// newPlan runs `underway new <slug> [title]`: the project is the main checkout's
// directory name, repo comes from origin, and the path is printed. Outside a
// repo the project is the current directory's name and repo is left empty, so
// a later `git init` there keeps the same project.
func newPlan(ctx context.Context, w io.Writer, r run.Runner, root string, args []string) error {
	if len(args) == 0 || !plan.SlugRE.MatchString(args[0]) {
		return errors.New("usage: underway new <slug> [title...], slug in a-z 0-9 -")
	}
	var project, repo string
	common, err := r.Output(ctx, "git", "rev-parse", "--path-format=absolute", "--git-common-dir")
	switch {
	case err == nil:
		project = filepath.Base(filepath.Dir(strings.TrimSpace(string(common))))
		url, _ := r.Output(ctx, "git", "remote", "get-url", "origin")
		repo = gitx.Repo(ctx, r, string(url))
	// shortcut: matches git's English message, so a localized git still errors; set LC_ALL=C there.
	case strings.Contains(err.Error(), "not a git repository"):
		if project, err = folderProject(root); err != nil {
			return err
		}
	default:
		return err // missing git, dubious ownership, broken .git: don't guess a project
	}
	f, err := plan.Create(root, project, args[0], strings.Join(args[1:], " "), "", repo, time.Now())
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, f)
	return err
}

// folderProject is the current folder's name, resolved like git resolves it.
// It refuses home and anything under the plans root, where a project name would be junk.
func folderProject(root string) (string, error) {
	wd, err := os.Getwd()
	if err == nil {
		wd, err = filepath.EvalSymlinks(wd)
	}
	if err != nil {
		return "", err
	}
	home, _ := os.UserHomeDir()
	if home != "" {
		if h, err := filepath.EvalSymlinks(home); err == nil && h == wd {
			return "", errors.New("not in a git repo: run it in the project's folder, not home")
		}
	}
	if r, err := filepath.EvalSymlinks(root); err == nil {
		if rel, err := filepath.Rel(r, wd); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return "", errors.New("not in a git repo: run it in the project's folder, not the plans folder")
		}
	}
	return filepath.Base(wd), nil
}
