package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"github.com/hionay/underway/internal/ghpr"
	"github.com/hionay/underway/internal/plan"
	"github.com/hionay/underway/internal/run"
	"github.com/hionay/underway/internal/tag"
)

const lsUsage = "usage: underway ls [project] [-a] [--json]"

// lsPR and lsPlan are the --json shapes.
type lsPR struct {
	PR     string `json:"pr"`
	State  string `json:"state"`
	Checks string `json:"checks"`
	Review string `json:"review"`
	Error  string `json:"error,omitempty"`
}

type lsPlan struct {
	Project   string   `json:"project"`
	Slug      string   `json:"slug"`
	Path      string   `json:"path"`
	Rel       string   `json:"rel"`
	Status    string   `json:"status"`
	Repo      string   `json:"repo"`
	BlockedBy []string `json:"blocked_by"`
	PRs       []lsPR   `json:"prs"`
	Need      string   `json:"need"`
	LastLog   string   `json:"last_log"`
}

// ls prints one line per plan with its PR states: underway ls [project] [-a] [--json].
func ls(ctx context.Context, w io.Writer, r run.Runner, root string, args []string) error {
	project, all, asJSON := "*", false, false
	for _, a := range args {
		switch {
		case a == "-a":
			all = true
		case a == "--json":
			asJSON = true
		case strings.HasPrefix(a, "-"):
			return fmt.Errorf("unknown flag %q\n%s", a, lsUsage)
		default:
			project = a
		}
	}
	// blockers may be done or dropped, so every status in every listed project is read
	plans, err := plan.List(root, project, true)
	if err != nil {
		return err
	}
	status := map[string]string{}
	for _, p := range plans {
		status[p.Label()] = p.Status
	}
	if !all {
		plans = slices.DeleteFunc(plans, plan.Plan.Hidden)
	}
	slices.SortFunc(plans, func(a, b plan.Plan) int { return strings.Compare(a.Rel, b.Rel) })
	prs := map[string][2]string{}
	for _, p := range plans {
		for _, pr := range p.PRs {
			prs[ghpr.Key(p.Repo, pr)] = [2]string{p.Repo, pr}
		}
	}
	states := ghpr.All(ctx, r, prs)
	in := tag.Inputs{States: states, Status: status} // Ended depends on panes, which ls doesn't see
	if asJSON {
		out := make([]lsPlan, len(plans))
		for i, p := range plans {
			abs, err := filepath.Abs(p.Path)
			if err != nil {
				return err
			}
			out[i] = lsPlan{
				Project: p.Project, Slug: p.Slug, Path: abs, Rel: p.Rel, Status: p.Status, Repo: p.Repo,
				BlockedBy: append([]string{}, p.BlockedBy...), PRs: []lsPR{},
				Need: tag.Need(p, in), LastLog: p.LastLog(),
			}
			for _, pr := range p.PRs {
				s := states[ghpr.Key(p.Repo, pr)]
				out[i].PRs = append(out[i].PRs, lsPR{PR: pr, State: s.State, Checks: s.Checks, Review: s.Review, Error: s.Err})
			}
		}
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(out)
	}
	lines := make([]string, len(plans))
	for i, p := range plans {
		lines[i] = lsLine(p, states, tag.Need(p, in))
	}
	slices.Sort(lines)
	_, err = io.WriteString(w, strings.Join(lines, ""))
	return err
}

func lsLine(p plan.Plan, states map[string]ghpr.PR, need string) string {
	var b strings.Builder
	for _, pr := range p.PRs {
		fmt.Fprintf(&b, " #%s:%s", pr, states[ghpr.Key(p.Repo, pr)].State)
	}
	if need != "" {
		b.WriteString("  <- " + need)
	}
	return fmt.Sprintf("%-8s %s%s\n", p.Status, p.Rel, b.String())
}
