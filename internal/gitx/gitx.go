// Package gitx holds the git commands underway runs.
package gitx

import (
	"context"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/hionay/underway/internal/run"
)

// Origin returns dir's origin as owner/name, "" if it has none or is not on GitHub.
func Origin(ctx context.Context, r run.Runner, dir string) string {
	remote, _ := r.Output(ctx, "git", "-C", dir, "remote", "get-url", "origin")
	return Repo(ctx, r, string(remote))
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

// Repo turns a GitHub remote URL into owner/name, "" for anything else. The host of an SSH URL can
// be an alias: one that isn't GitHub's is looked up in the user's SSH config, without connecting.
func Repo(ctx context.Context, r run.Runner, remote string) string {
	host, path, ssh := splitURL(remote)
	if ssh && !isGitHub(host) && host != "" && host[0] != '-' { // a leading - would be an ssh option
		out, _ := r.Output(ctx, "ssh", "-G", host)
		for line := range strings.Lines(string(out)) {
			if h, ok := strings.CutPrefix(line, "hostname "); ok {
				host = strings.TrimSpace(h)
			}
		}
	}
	repo := strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	if owner, name, ok := strings.Cut(repo, "/"); !isGitHub(host) || !ok || owner == "" || name == "" || strings.Contains(name, "/") {
		return ""
	}
	return repo
}

// splitURL is a remote URL's host, without user and port, and its path. ssh says git reaches it over
// SSH: ssh://host/path or host:path. A local path has no host.
func splitURL(remote string) (host, path string, ssh bool) {
	remote = strings.TrimSpace(remote)
	if strings.Contains(remote, "://") {
		u, err := url.Parse(remote)
		if err != nil {
			return "", "", false
		}
		return u.Hostname(), u.Path, strings.Contains(u.Scheme, "ssh")
	}
	host, path, ok := strings.Cut(remote, ":")
	if !ok || strings.Contains(host, "/") {
		return "", "", false
	}
	return host[strings.LastIndex(host, "@")+1:], path, true
}

func isGitHub(host string) bool {
	switch strings.ToLower(host) {
	case "github.com", "www.github.com", "ssh.github.com": // ssh. is GitHub's SSH on port 443
		return true
	}
	return false
}
