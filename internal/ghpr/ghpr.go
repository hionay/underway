// Package ghpr fetches pull request states through the gh CLI.
package ghpr

import (
	"context"
	"encoding/json"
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

// PR is one pull request as gh reports it.
type PR struct {
	State  string // OPEN, MERGED, CLOSED or Unknown
	Checks string // fail, pending, pass, or "" when there are no checks
	Review string // gh's reviewDecision verbatim
}

// Fetch returns the PR's state, checks summary and review decision.
// pr may be "owner/repo#n", which overrides repo.
func Fetch(ctx context.Context, r run.Runner, repo, pr string) PR {
	if i := strings.LastIndex(pr, "#"); i >= 0 {
		repo, pr = pr[:i], pr[i+1:]
	}
	unknown := PR{State: Unknown}
	if repo == "" { // gh -R "" could fall back to the cwd repo and answer for the wrong PR
		return unknown
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	select {
	case limit <- struct{}{}:
		defer func() { <-limit }()
	case <-ctx.Done():
		return unknown
	}
	out, err := r.Output(ctx, "gh", "pr", "view", pr, "-R", repo, "--json", "state,statusCheckRollup,reviewDecision")
	if err != nil {
		return unknown
	}
	var v struct {
		State          string `json:"state"`
		ReviewDecision string `json:"reviewDecision"`
		Rollup         []struct {
			Typename   string `json:"__typename"`
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
			State      string `json:"state"`
		} `json:"statusCheckRollup"`
	}
	if json.Unmarshal(out, &v) != nil || v.State == "" {
		return unknown
	}
	p := PR{State: v.State, Review: v.ReviewDecision}
	pend := false
	for _, c := range v.Rollup {
		if c.Typename == "StatusContext" {
			switch c.State {
			case "FAILURE", "ERROR":
				p.Checks = "fail"
			case "PENDING", "EXPECTED":
				pend = true
			}
			continue
		}
		switch c.Conclusion { // CANCELLED is not a failure: superseded runs get cancelled on every push
		case "FAILURE", "TIMED_OUT", "ACTION_REQUIRED", "STARTUP_FAILURE":
			p.Checks = "fail"
		}
		if c.Status != "COMPLETED" {
			pend = true
		}
	}
	switch {
	case p.Checks == "fail":
	case pend:
		p.Checks = "pending"
	case len(v.Rollup) > 0:
		p.Checks = "pass"
	}
	return p
}

// Key identifies one PR across plans.
func Key(repo, pr string) string { return repo + "#" + pr }

// All fetches every PR concurrently and returns them by Key.
func All(ctx context.Context, r run.Runner, prs map[string][2]string) map[string]PR {
	type res struct {
		k string
		p PR
	}
	ch := make(chan res)
	for k, rp := range prs {
		go func() { ch <- res{k, Fetch(ctx, r, rp[0], rp[1])} }()
	}
	out := make(map[string]PR, len(prs))
	for range prs {
		x := <-ch
		out[x.k] = x.p
	}
	return out
}
