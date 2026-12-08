package main

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/hionay/plandeck/internal/ghpr"
	"github.com/hionay/plandeck/internal/plan"
	"github.com/hionay/plandeck/internal/run"
)

// ls prints the same lines as the `plans` shell function: plandeck ls [project] [-a].
func ls(ctx context.Context, w io.Writer, r run.Runner, root string, args []string) error {
	project, all := "*", false
	for _, a := range args {
		if a == "-a" {
			all = true
		} else {
			project = a
		}
	}
	plans, err := plan.List(root, project, all)
	if err != nil {
		return err
	}
	prs := map[string][2]string{}
	for _, p := range plans {
		for _, pr := range p.PRs {
			prs[ghpr.Key(p.Repo, pr)] = [2]string{p.Repo, pr}
		}
	}
	states := ghpr.All(ctx, r, prs)
	lines := make([]string, len(plans))
	for i, p := range plans {
		lines[i] = lsLine(p, states)
	}
	slices.Sort(lines)
	_, err = io.WriteString(w, strings.Join(lines, ""))
	return err
}

func lsLine(p plan.Plan, states map[string]ghpr.PR) string {
	var b strings.Builder
	merged := 0
	for _, pr := range p.PRs {
		s := states[ghpr.Key(p.Repo, pr)].State
		fmt.Fprintf(&b, " #%s:%s", pr, s)
		if s == "MERGED" {
			merged++
		}
	}
	if len(p.PRs) > 0 && merged == len(p.PRs) && p.Status == "active" {
		b.WriteString("  <- all merged")
	}
	return fmt.Sprintf("%-8s %s%s\n", p.Status, p.Rel, b.String())
}
