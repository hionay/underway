// Package tag says why a plan needs the user: the short words the TUI and ls show.
package tag

import (
	"slices"
	"strings"
	"time"

	"github.com/hionay/underway/internal/ghpr"
	"github.com/hionay/underway/internal/plan"
)

// Inputs is what Need knows besides the plan itself. Any field may be nil.
type Inputs struct {
	States map[string]ghpr.PR // PR states by ghpr.Key
	Status map[string]string  // every plan's status by project/slug, done and dropped included
	Ended  map[string]string  // last Log line of a plan whose pane ended, by project/slug
	Tokens map[string]int     // context size of the agent in a plan's open pane, by project/slug
	Limit  int                // Tokens at which an active plan needs a hand over; 0 is off
}

// Need says why p needs you, or "". Reasons are words, not keys: action keys are user config.
func Need(p plan.Plan, in Inputs) string {
	if p.Status == plan.Invalid {
		return "fix front matter"
	}
	if _, ok := Question(p); ok {
		return "agent asks"
	}
	prs := make([]ghpr.PR, len(p.PRs))
	for i, pr := range p.PRs {
		prs[i] = in.States[ghpr.Key(p.Repo, pr)]
	}
	switch {
	case p.Status == "active" && Landed(p, in.States):
		return "close"
	case slices.ContainsFunc(prs, func(x ghpr.PR) bool { return x.State == "OPEN" && x.Checks == "fail" }):
		return "ci failed"
	case slices.ContainsFunc(prs, func(x ghpr.PR) bool { return x.State == "OPEN" && x.Review == "CHANGES_REQUESTED" }):
		return "changes requested"
	case p.Status == "active" && in.Limit > 0 && in.Tokens[p.Label()] >= in.Limit:
		return "hand over"
	case p.Status == "ready" || p.Status == "active":
		if last, ok := in.Ended[p.Label()]; ok && last == p.LastLog() { // its pane ended and no Log line came since
			return "no log line"
		}
		if p.Status == "active" {
			return ""
		}
		if len(Blockers(p, in.Status)) > 0 {
			return ""
		}
		return "run"
	}
	return ""
}

// Blockers is p's blocked_by slugs that are not done, missing and dropped ones included;
// status is by project/slug.
func Blockers(p plan.Plan, status map[string]string) []string {
	var out []string
	for _, b := range p.BlockedBy {
		if status[p.Project+"/"+b] != "done" {
			out = append(out, b)
		}
	}
	return out
}

// Question is what a ready or active plan's agent asks you: the text after ASK: when the last
// Log line is "- YYYY-MM-DD ASK: ...".
func Question(p plan.Plan) (string, bool) {
	if p.Status != "ready" && p.Status != "active" {
		return "", false
	}
	rest, ok := strings.CutPrefix(p.LastLog(), "- ")
	if !ok || len(rest) < 11 {
		return "", false
	}
	if _, err := time.Parse(time.DateOnly, rest[:10]); err != nil {
		return "", false
	}
	q, ok := strings.CutPrefix(rest[10:], " ASK:")
	return strings.TrimSpace(q), ok
}

// Landed reports that p's work is in: every PR is MERGED or CLOSED and at least one is MERGED.
// A closed PR is one given up on or replaced, so it doesn't hold the close back;
// a plan whose PRs are all closed landed nothing and is dropped, not closed.
func Landed(p plan.Plan, states map[string]ghpr.PR) bool {
	merged := false
	for _, pr := range p.PRs {
		switch states[ghpr.Key(p.Repo, pr)].State {
		case "MERGED":
			merged = true
		case "CLOSED":
		default:
			return false
		}
	}
	return merged
}
