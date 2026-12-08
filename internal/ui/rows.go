package ui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/hionay/plandeck/internal/ghpr"
	"github.com/hionay/plandeck/internal/plan"
)

// need says why p needs you, or "". status holds every loaded plan's status by project/slug.
// Reasons are words, not keys: action keys are user config.
func need(p plan.Plan, states map[string]ghpr.PR, status map[string]string) string {
	if p.Status == plan.Invalid {
		return "fix front matter"
	}
	prs := make([]ghpr.PR, len(p.PRs))
	merged := 0
	for i, pr := range p.PRs {
		prs[i] = states[ghpr.Key(p.Repo, pr)]
		if prs[i].State == "MERGED" {
			merged++
		}
	}
	switch {
	case p.Status == "active" && len(prs) > 0 && merged == len(prs):
		return "close"
	case slices.ContainsFunc(prs, func(x ghpr.PR) bool { return x.State == "OPEN" && x.Checks == "fail" }):
		return "ci failed"
	case slices.ContainsFunc(prs, func(x ghpr.PR) bool { return x.State == "OPEN" && x.Review == "CHANGES_REQUESTED" }):
		return "changes requested"
	case p.Status == "ready":
		for _, b := range p.BlockedBy { // a blocker that is not loaded (done and hidden, or missing) does not count; g still runs preflight
			if s, ok := status[p.Project+"/"+b]; ok && s != "done" {
				return ""
			}
		}
		return "run"
	}
	return ""
}

// rank returns ps sorted: plans that need you first, then newest created, then Rel.
func rank(ps []plan.Plan, states map[string]ghpr.PR, status map[string]string) []plan.Plan {
	out := slices.Clone(ps)
	needs := make(map[string]bool, len(out))
	for _, p := range out {
		needs[p.Rel] = need(p, states, status) != ""
	}
	slices.SortStableFunc(out, func(a, b plan.Plan) int {
		if na, nb := needs[a.Rel], needs[b.Rel]; na != nb {
			if na {
				return -1
			}
			return 1
		}
		if c := b.Created.Compare(a.Created); c != 0 {
			return c
		}
		return strings.Compare(a.Rel, b.Rel)
	})
	return out
}

// prLine is the PRs' part of a row and of the detail view: state, then CI and review marks.
func prLine(p plan.Plan, states map[string]ghpr.PR) string {
	var b strings.Builder
	for _, pr := range p.PRs {
		x, ok := states[ghpr.Key(p.Repo, pr)]
		if !ok {
			x.State = pending
		}
		ref := "#" + pr
		if strings.Contains(pr, "#") {
			ref = pr
		}
		fmt.Fprintf(&b, " %s:%s", ref, x.State)
		switch x.Checks {
		case "fail":
			b.WriteString(" ✗ci")
		case "pending":
			b.WriteString(" …ci")
		}
		switch x.Review {
		case "CHANGES_REQUESTED":
			b.WriteString(" changes")
		case "APPROVED":
			b.WriteString(" approved")
		}
	}
	return b.String()
}
