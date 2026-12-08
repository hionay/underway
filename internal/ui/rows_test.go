package ui

import (
	"slices"
	"testing"
	"time"

	"github.com/hionay/plandeck/internal/ghpr"
	"github.com/hionay/plandeck/internal/plan"
)

func TestNeed(t *testing.T) {
	st := func(ps ...ghpr.PR) map[string]ghpr.PR {
		m := map[string]ghpr.PR{}
		for i, p := range ps {
			m[ghpr.Key("o/r", string(rune('1'+i)))] = p
		}
		return m
	}
	merged, open := ghpr.PR{State: "MERGED"}, ghpr.PR{State: "OPEN"}
	active := plan.Plan{Project: "proj", Status: "active", Repo: "o/r", PRs: []string{"1", "2"}}
	one := plan.Plan{Project: "proj", Status: "active", Repo: "o/r", PRs: []string{"1"}}
	ready := plan.Plan{Project: "proj", Status: "ready", BlockedBy: []string{"b"}}
	cases := []struct {
		name   string
		p      plan.Plan
		states map[string]ghpr.PR
		status map[string]string
		want   string
	}{
		{"all merged", active, st(merged, merged), nil, "close"},
		{"one open", active, st(merged, open), nil, ""},
		{"ci failed", one, st(ghpr.PR{State: "OPEN", Checks: "fail"}), nil, "ci failed"},
		{"merged with failed ci", plan.Plan{Status: "done", Repo: "o/r", PRs: []string{"1"}}, st(ghpr.PR{State: "MERGED", Checks: "fail"}), nil, ""},
		{"changes requested", one, st(ghpr.PR{State: "OPEN", Review: "CHANGES_REQUESTED"}), nil, "changes requested"},
		{"blocked", ready, nil, map[string]string{"proj/b": "active"}, ""},
		{"blocker done", ready, nil, map[string]string{"proj/b": "done"}, "run"},
		{"blocker not loaded", ready, nil, map[string]string{}, "run"},
		{"draft", plan.Plan{Status: "draft"}, nil, nil, ""},
		{"done", plan.Plan{Status: "done"}, nil, nil, ""},
		{"invalid", plan.Plan{Status: plan.Invalid}, nil, nil, "fix front matter"},
		{"gh failing", active, st(ghpr.PR{State: ghpr.Unknown}, ghpr.PR{State: ghpr.Unknown}), nil, ""},
		{"not fetched yet", active, nil, nil, ""},
		{"invalid beats close", plan.Plan{Status: plan.Invalid, Repo: "o/r", PRs: []string{"1"}}, st(merged), nil, "fix front matter"},
		{"ci beats changes", one, st(ghpr.PR{State: "OPEN", Checks: "fail", Review: "CHANGES_REQUESTED"}), nil, "ci failed"},
	}
	for _, c := range cases {
		if got := need(c.p, c.states, c.status); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestRank(t *testing.T) {
	d := func(day int) time.Time { return time.Date(2026, 12, day, 0, 0, 0, 0, time.Local) }
	ps := []plan.Plan{
		{Rel: "p/a.md", Status: "draft", Created: d(1)},
		{Rel: "p/b.md", Status: "draft", Created: d(8)},
		{Rel: "p/c.md", Status: "ready", Created: time.Date(2026, 11, 1, 0, 0, 0, 0, time.Local)},
		{Rel: "p/d.md", Status: plan.Invalid},
		{Rel: "p/0e.md", Status: "draft", Created: d(8)},
	}
	var got []string
	for _, p := range rank(ps, nil, nil) {
		got = append(got, p.Rel)
	}
	if want := []string{"p/c.md", "p/d.md", "p/0e.md", "p/b.md", "p/a.md"}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestPRLine(t *testing.T) {
	p := plan.Plan{Repo: "o/r", PRs: []string{"1", "o/a#4", "5"}}
	states := map[string]ghpr.PR{
		ghpr.Key("o/r", "1"):     {State: "OPEN", Checks: "fail", Review: "CHANGES_REQUESTED"},
		ghpr.Key("o/r", "o/a#4"): {State: "MERGED", Checks: "pending", Review: "APPROVED"},
	}
	if got, want := prLine(p, states), " #1:OPEN ✗ci changes o/a#4:MERGED …ci approved #5:…"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
