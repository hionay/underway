// Package ghpr fetches pull request states through the gh CLI.
package ghpr

import (
	"context"
	"strings"
	"time"

	"github.com/hionay/plandeck/internal/run"
)

// Unknown is shown when gh fails or is missing, matching `plans`.
const Unknown = "?"

// limit caps concurrent gh processes across the whole app.
var limit = make(chan struct{}, 8)

// timeout keeps a hung gh (network stall, auth prompt) from leaving a row on … forever.
const timeout = 15 * time.Second

// State returns the PR's state (OPEN, MERGED, CLOSED) or Unknown.
func State(ctx context.Context, r run.Runner, repo, pr string) string {
	if repo == "" { // gh -R "" could fall back to the cwd repo and answer for the wrong PR
		return Unknown
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	select {
	case limit <- struct{}{}:
		defer func() { <-limit }()
	case <-ctx.Done():
		return Unknown
	}
	out, err := r.Output(ctx, "gh", "pr", "view", pr, "-R", repo, "--json", "state", "-q", ".state")
	s := strings.TrimSpace(string(out))
	if err != nil || s == "" {
		return Unknown
	}
	return s
}

// Key identifies one PR across plans.
func Key(repo, pr string) string { return repo + "#" + pr }

// All fetches every PR concurrently and returns states by Key.
func All(ctx context.Context, r run.Runner, prs map[string][2]string) map[string]string {
	type res struct{ k, s string }
	ch := make(chan res)
	for k, rp := range prs {
		go func() { ch <- res{k, State(ctx, r, rp[0], rp[1])} }()
	}
	out := make(map[string]string, len(prs))
	for range prs {
		x := <-ch
		out[x.k] = x.s
	}
	return out
}
