package tag

import (
	"testing"

	"github.com/hionay/underway/internal/ghpr"
	"github.com/hionay/underway/internal/plan"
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
		{"all merged", active, st(merged, merged), nil, "finish"},
		{"merged and closed", active, st(merged, ghpr.PR{State: "CLOSED"}), nil, "finish"},
		{"all closed", active, st(ghpr.PR{State: "CLOSED"}, ghpr.PR{State: "CLOSED"}), nil, ""},
		{"one open", active, st(merged, open), nil, ""},
		{"ci failed", one, st(ghpr.PR{State: "OPEN", Checks: "fail"}), nil, "ci failed"},
		{"merged with failed ci", plan.Plan{Status: "done", Repo: "o/r", PRs: []string{"1"}}, st(ghpr.PR{State: "MERGED", Checks: "fail"}), nil, ""},
		{"changes requested", one, st(ghpr.PR{State: "OPEN", Review: "CHANGES_REQUESTED"}), nil, "changes requested"},
		{"blocked", ready, nil, map[string]string{"proj/b": "active"}, ""},
		{"blocker done", ready, nil, map[string]string{"proj/b": "done"}, "run"},
		{"blocker missing", ready, nil, map[string]string{}, ""},
		{"blocker dropped", ready, nil, map[string]string{"proj/b": "dropped"}, ""},
		{"draft", plan.Plan{Status: "draft"}, nil, nil, ""},
		{"done", plan.Plan{Status: "done"}, nil, nil, ""},
		{"invalid", plan.Plan{Status: plan.Invalid}, nil, nil, "fix front matter"},
		{"gh failing", active, st(ghpr.PR{State: ghpr.Unknown}, ghpr.PR{State: ghpr.Unknown}), nil, ""},
		{"not fetched yet", active, nil, nil, ""},
		{"invalid beats close", plan.Plan{Status: plan.Invalid, Repo: "o/r", PRs: []string{"1"}}, st(merged), nil, "fix front matter"},
		{"ci beats changes", one, st(ghpr.PR{State: "OPEN", Checks: "fail", Review: "CHANGES_REQUESTED"}), nil, "ci failed"},
		{"asks", withLog(one, "- 2026-12-09 ASK: x or y?"), nil, nil, "agent asks"},
		{"asks with a time", withLog(one, "- 2026-12-09 14:32 ASK: x or y?"), nil, nil, "agent asks"},
		{"answered with a time", withLog(one, "- 2026-12-09 14:32 ASK: x?\n- 2026-12-09 14:40 ANSWER: x"), nil, nil, ""},
		{"asks beats close", withLog(one, "- 2026-12-09 ASK: x or y?"), st(merged), nil, "agent asks"},
		{"asks ready", withLog(plan.Plan{Status: "ready"}, "- 2026-12-09 ASK: x?"), nil, nil, "agent asks"},
		{"asks draft", withLog(plan.Plan{Status: "draft"}, "- 2026-12-09 ASK: x?"), nil, nil, ""},
		{"answered", withLog(one, "- 2026-12-09 ASK: x?\n- 2026-12-09 x"), nil, nil, ""},
		{"asked about", withLog(one, "- 2026-12-09 asked about X"), nil, nil, ""},
	}
	for _, c := range cases {
		if got := Need(c.p, Inputs{States: c.states, Status: c.status}); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}

	ended := map[string]string{"proj/s": "- 2026-01-01 a"}
	same := withLog(plan.Plan{Project: "proj", Slug: "s", Status: "active"}, "- 2026-01-01 a")
	for _, c := range []struct {
		name string
		p    plan.Plan
		want string
	}{
		{"pane ended, no log line", same, "no log line"},
		{"ready too", func() plan.Plan { p := same; p.Status = "ready"; return p }(), "no log line"},
		{"log line written", withLog(same, "- 2026-01-01 a\n- 2026-01-02 b"), ""},
		{"done", func() plan.Plan { p := same; p.Status = "done"; return p }(), ""},
		{"finish beats no log line", func() plan.Plan { p := same; p.Repo, p.PRs = "o/r", []string{"1"}; return p }(), "finish"},
		{"asks beats ci failed", func() plan.Plan {
			p := withLog(same, "- 2026-01-01 ASK: x?")
			p.Repo, p.PRs = "o/r", []string{"2"}
			return p
		}(), "agent asks"},
	} {
		states := st(merged, ghpr.PR{State: "OPEN", Checks: "fail"})
		if got := Need(c.p, Inputs{States: states, Ended: ended}); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func withLog(p plan.Plan, log string) plan.Plan {
	p.Body = "## Log\n" + log + "\n"
	return p
}

func TestNeedHandOver(t *testing.T) {
	active := plan.Plan{Project: "proj", Slug: "s", Status: "active", Repo: "o/r", PRs: []string{"1"}}
	for _, c := range []struct {
		name   string
		p      plan.Plan
		tokens int
		limit  int
		states map[string]ghpr.PR
		ended  map[string]string
		want   string
	}{
		{"under", active, 149999, 150000, nil, nil, ""},
		{"at the limit", active, 150000, 150000, nil, nil, "hand over"},
		{"over", active, 200000, 150000, nil, nil, "hand over"},
		{"limit off", active, 900000, 0, nil, nil, ""},
		{"ready", func() plan.Plan { p := active; p.Status = "ready"; return p }(), 200000, 150000, nil, nil, "run"},
		{"draft", func() plan.Plan { p := active; p.Status = "draft"; return p }(), 200000, 150000, nil, nil, ""},
		{"changes requested first", active, 200000, 150000, map[string]ghpr.PR{ghpr.Key("o/r", "1"): {State: "OPEN", Review: "CHANGES_REQUESTED"}}, nil, "changes requested"},
		{"before no log line", active, 200000, 150000, nil, map[string]string{"proj/s": ""}, "hand over"},
	} {
		in := Inputs{States: c.states, Ended: c.ended, Tokens: map[string]int{"proj/s": c.tokens}, Limit: c.limit}
		if got := Need(c.p, in); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// TestLanded: close accepts closed PRs next to merged ones, but not open, unknown or only-closed PRs.
func TestLanded(t *testing.T) {
	p := plan.Plan{Repo: "o/r", PRs: []string{"1", "2", "o/x#3"}}
	st := func(a, b, c string) map[string]ghpr.PR {
		return map[string]ghpr.PR{
			ghpr.Key(p.Repo, "1"):     {State: a},
			ghpr.Key(p.Repo, "2"):     {State: b},
			ghpr.Key(p.Repo, "o/x#3"): {State: c},
		}
	}
	for _, tc := range []struct {
		name    string
		a, b, c string
		want    bool
	}{
		{"all merged", "MERGED", "MERGED", "MERGED", true},
		{"merged and closed", "MERGED", "CLOSED", "MERGED", true},
		{"all closed", "CLOSED", "CLOSED", "CLOSED", false},
		{"one open", "MERGED", "CLOSED", "OPEN", false},
		{"one unknown", "MERGED", "MERGED", ghpr.Unknown, false},
	} {
		if got := Landed(p, st(tc.a, tc.b, tc.c)); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}
