package ui

import (
	"bytes"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/list"
	"github.com/charmbracelet/x/ansi"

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
		{"asks", withLog(one, "- 2026-12-09 ASK: x or y?"), nil, nil, "agent asks"},
		{"asks beats close", withLog(one, "- 2026-12-09 ASK: x or y?"), st(merged), nil, "agent asks"},
		{"asks ready", withLog(plan.Plan{Status: "ready"}, "- 2026-12-09 ASK: x?"), nil, nil, "agent asks"},
		{"asks draft", withLog(plan.Plan{Status: "draft"}, "- 2026-12-09 ASK: x?"), nil, nil, ""},
		{"answered", withLog(one, "- 2026-12-09 ASK: x?\n- 2026-12-09 x"), nil, nil, ""},
		{"asked about", withLog(one, "- 2026-12-09 asked about X"), nil, nil, ""},
	}
	for _, c := range cases {
		if got := need(c.p, c.states, c.status, nil); got != c.want {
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
		{"close beats no log line", func() plan.Plan { p := same; p.Repo, p.PRs = "o/r", []string{"1"}; return p }(), "close"},
		{"asks beats ci failed", func() plan.Plan {
			p := withLog(same, "- 2026-01-01 ASK: x?")
			p.Repo, p.PRs = "o/r", []string{"2"}
			return p
		}(), "agent asks"},
	} {
		states := st(merged, ghpr.PR{State: "OPEN", Checks: "fail"})
		if got := need(c.p, states, nil, ended); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func withLog(p plan.Plan, log string) plan.Plan {
	p.Body = "## Log\n" + log + "\n"
	return p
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
	for _, p := range rank(ps, nil, nil, nil) {
		got = append(got, p.Rel)
	}
	if want := []string{"p/d.md", "p/c.md", "p/0e.md", "p/b.md", "p/a.md"}; !slices.Equal(got, want) {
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

func TestPRMarks(t *testing.T) {
	p := plan.Plan{Repo: "o/r", PRs: []string{"1", "o/a#4", "x/b#5", "6"}}
	states := map[string]ghpr.PR{
		ghpr.Key("o/r", "1"):     {State: "OPEN", Checks: "fail", Review: "CHANGES_REQUESTED"},
		ghpr.Key("o/r", "o/a#4"): {State: "MERGED", Checks: "fail", Review: "APPROVED"},
		ghpr.Key("o/r", "x/b#5"): {State: "CLOSED"},
	}
	if got, want := ansi.Strip(prMarks(p, states)), "#1 ● ✗ci changes  a#4 ✓  x/b#5 ✕  #6 …"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestRowFits: a long row on a narrow list stays inside the width and keeps its tag.
func TestRowFits(t *testing.T) {
	p := plan.Plan{Title: "Timeout cleanup: what is left (orders and checkout retry limits)", Rel: "web/session-timeouts-cleanup.md",
		Status: "active", PRs: []string{"Globex/checkout#41", "Globex/orders#317"}}
	states := map[string]ghpr.PR{
		ghpr.Key(p.Repo, p.PRs[0]): {State: "MERGED"},
		ghpr.Key(p.Repo, p.PRs[1]): {State: "MERGED"},
	}
	d := newDelegate(dragon, true)
	for _, w := range []int{12, 20} { // narrower than the tag needs
		l := list.New([]list.Item{item{p: p, states: states}}, d, w, 10)
		var b bytes.Buffer
		d.Render(&b, l, 0, l.Items()[0])
		for s := range strings.SplitSeq(b.String(), "\n") {
			if ansi.StringWidth(s) > w {
				t.Errorf("width %d: line %q too wide", w, ansi.Strip(s))
			}
		}
	}
	l := list.New([]list.Item{item{p: p, states: states}}, d, 72, 10)
	var b bytes.Buffer
	d.Render(&b, l, 0, l.Items()[0])
	lines := strings.Split(b.String(), "\n")
	// one row is the whole page: frame top with its section, title, meta, frame bottom
	if len(lines) != 4 || !strings.HasPrefix(ansi.Strip(lines[0]), "╭─ ACTIVE 1 ─") || !strings.HasPrefix(ansi.Strip(lines[3]), "╰─") {
		t.Fatalf("%d lines: %q", len(lines), b.String())
	}
	for _, s := range lines {
		if w := ansi.StringWidth(s); w != 72 {
			t.Errorf("width %d != 72: %q", w, ansi.Strip(s))
		}
	}
	if head := ansi.Strip(lines[1]); !strings.HasSuffix(head, "close │") || !strings.Contains(head, "…") {
		t.Errorf("title line %q", head)
	}
	if meta := ansi.Strip(lines[2]); !strings.Contains(meta, "web/session-timeouts-cleanup  ") || !strings.Contains(meta, "checkout#41 ✓") {
		t.Errorf("meta line %q", meta)
	}
}

func TestPRMarksNoRepo(t *testing.T) {
	for prs, want := range map[string]string{"o/a#1 o/b#2": "a#1 …  b#2 …", "o/a#1 x/b#2": "o/a#1 …  x/b#2 …"} {
		if got := ansi.Strip(prMarks(plan.Plan{PRs: strings.Fields(prs)}, nil)); got != want {
			t.Errorf("%s: got %q, want %q", prs, got, want)
		}
	}
}
