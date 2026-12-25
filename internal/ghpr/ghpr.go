// Package ghpr fetches pull request states through the gh CLI.
package ghpr

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/hionay/underway/internal/run"
)

// Unknown is shown when gh fails or is missing.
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
	Err    string // why State is Unknown: gh's first error line, or underway's own words
}

// split is pr's repository and number: "owner/repo#n" overrides repo, "#n" does not.
func split(repo, pr string) (string, string) {
	if i := strings.LastIndex(pr, "#"); i >= 0 {
		return cmp.Or(pr[:i], repo), pr[i+1:]
	}
	return repo, pr
}

const noRepo = "no repo in front matter"

// Open shows the PR in the browser, through gh, which picks the browser. pr is as for Fetch.
func Open(ctx context.Context, r run.Runner, repo, pr string) error {
	repo, pr = split(repo, pr)
	if repo == "" { // as in Fetch: never the cwd's repo
		return errors.New(noRepo)
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	_, err := r.Output(ctx, "gh", "pr", "view", pr, "-R", repo, "--web")
	return err
}

// Fetch returns the PR's state, checks summary and review decision.
// pr may be "owner/repo#n", which overrides repo.
func Fetch(ctx context.Context, r run.Runner, repo, pr string) PR {
	repo, pr = split(repo, pr)
	unknown := func(why string) PR { return PR{State: Unknown, Err: why} }
	if repo == "" { // gh -R "" could fall back to the cwd repo and answer for the wrong PR
		return unknown(noRepo)
	}
	select {
	case limit <- struct{}{}:
		defer func() { <-limit }()
	case <-ctx.Done():
		return unknown(ctxWhy(ctx))
	}
	ctx, cancel := context.WithTimeout(ctx, timeout) // from here: the wait for a slot is not gh's
	defer cancel()
	out, err := r.Output(ctx, "gh", "pr", "view", pr, "-R", repo, "--json", "state,statusCheckRollup,reviewDecision")
	if err != nil {
		if ctx.Err() != nil {
			return unknown(ctxWhy(ctx))
		}
		return unknown(firstLine(err.Error()))
	}
	var v struct {
		State          string `json:"state"`
		ReviewDecision string `json:"reviewDecision"`
		Rollup         []struct {
			Typename   string `json:"__typename"`
			Name       string `json:"name"`
			Workflow   string `json:"workflowName"`
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
			State      string `json:"state"`
		} `json:"statusCheckRollup"`
	}
	if json.Unmarshal(out, &v) != nil || v.State == "" {
		return unknown("gh returned no state")
	}
	p := PR{State: v.State, Review: v.ReviewDecision}
	pend, final := false, false // final: a failure no other run can have replaced
	runs := map[[2]string]int{}
	for _, c := range v.Rollup {
		runs[[2]string{c.Workflow, c.Name}]++
	}
	for _, c := range v.Rollup {
		if c.Typename == "StatusContext" {
			switch c.State {
			case "FAILURE", "ERROR":
				p.Checks, final = "fail", true
			case "PENDING", "EXPECTED":
				pend = true
			}
			continue
		}
		switch c.Conclusion { // CANCELLED is not a failure: superseded runs get cancelled on every push
		case "FAILURE", "TIMED_OUT", "ACTION_REQUIRED", "STARTUP_FAILURE":
			p.Checks = "fail"
			final = final || runs[[2]string{c.Workflow, c.Name}] == 1
		}
		if c.Status != "COMPLETED" {
			pend = true
		}
	}
	switch {
	case p.Checks == "fail":
		if !final && p.State == "OPEN" {
			if p.Checks, err = newest(ctx, r, repo, pr); err != nil {
				if ctx.Err() != nil {
					return unknown(ctxWhy(ctx))
				}
				return unknown(firstLine(err.Error())) // not "fail": the last good state stays, and no false alert
			}
		}
	case pend:
		p.Checks = "pending"
	case len(v.Rollup) > 0:
		p.Checks = "pass"
	}
	return p
}

// newest is the checks summary from gh pr checks, which counts only the newest run of a check per
// event; gh pr view also lists the runs it replaced and does not name the event.
func newest(ctx context.Context, r run.Runner, repo, pr string) (string, error) {
	out, err := r.Output(ctx, "gh", "pr", "checks", pr, "-R", repo, "--json", "bucket")
	if err != nil {
		return "", err
	}
	var checks []struct{ Bucket string }
	if json.Unmarshal(out, &checks) != nil || len(checks) == 0 {
		return "", errors.New("gh returned no checks")
	}
	sum := "pass"
	for _, c := range checks {
		switch c.Bucket {
		case "fail":
			return "fail", nil
		case "pending":
			sum = "pending"
		}
	}
	return sum, nil
}

// ctxWhy names why ctx ended: a deadline is a timeout, anything else a cancel (a quit or a newer fetch).
func ctxWhy(ctx context.Context) string {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "gh timed out after " + timeout.String()
	}
	return "gh fetch cancelled"
}

// firstLine is the first line of s, trimmed and cut to 80 runes.
func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > 80 {
		s = string(r[:79]) + "…"
	}
	return s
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
