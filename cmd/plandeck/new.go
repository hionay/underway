package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/hionay/plandeck/internal/plan"
	"github.com/hionay/plandeck/internal/run"
)

// newPlan mirrors `plan <slug> <title...>`: the project is the main checkout's
// directory name, repo comes from origin, and the path is printed.
func newPlan(ctx context.Context, w io.Writer, r run.Runner, root string, args []string) error {
	if len(args) == 0 || !plan.SlugRE.MatchString(args[0]) {
		return errors.New("usage: plandeck new <slug> [title...], slug in a-z 0-9 -")
	}
	common, err := r.Output(ctx, "git", "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return errors.New("not in a git repo")
	}
	project := filepath.Base(filepath.Dir(strings.TrimSpace(string(common))))
	url, _ := r.Output(ctx, "git", "remote", "get-url", "origin")
	f, err := plan.Create(root, project, args[0], strings.Join(args[1:], " "), repoFromURL(string(url)), time.Now())
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, f)
	return err
}

// repoFromURL turns a GitHub remote URL into owner/name, "" for anything else.
func repoFromURL(url string) string {
	_, after, ok := strings.Cut(strings.TrimSpace(url), "github.com")
	if !ok || after == "" || (after[0] != ':' && after[0] != '/') {
		return ""
	}
	return strings.TrimSuffix(strings.TrimSuffix(after[1:], "/"), ".git")
}
