// Package gitx holds the git commands underway runs.
package gitx

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/hionay/underway/internal/run"
)

// Origin returns dir's origin as owner/name, "" if it has none or is not on GitHub.
func Origin(ctx context.Context, r run.Runner, dir string) string {
	url, _ := r.Output(ctx, "git", "-C", dir, "remote", "get-url", "origin")
	return RepoFromURL(string(url))
}

// IsMainCheckout reports whether dir is the top of a main checkout: not a subfolder, not a linked worktree.
func IsMainCheckout(ctx context.Context, r run.Runner, dir string) bool {
	out, err := r.Output(ctx, "git", "-C", dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return false
	}
	a, err1 := filepath.EvalSymlinks(strings.TrimSpace(string(out)))
	b, err2 := filepath.EvalSymlinks(filepath.Join(dir, ".git"))
	return err1 == nil && err2 == nil && a == b
}

// RepoFromURL turns a GitHub remote URL into owner/name, "" for anything else.
func RepoFromURL(url string) string {
	_, after, ok := strings.Cut(strings.TrimSpace(url), "github.com")
	if !ok || after == "" || (after[0] != ':' && after[0] != '/') {
		return ""
	}
	return strings.TrimSuffix(strings.TrimSuffix(after[1:], "/"), ".git")
}
