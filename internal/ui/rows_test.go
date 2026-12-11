package ui

import (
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
		{Rel: "p/a.md", Status: "draft", Created: d(9), Touched: d(1)}, // created last, touched first: sorts last
		{Rel: "p/b.md", Status: "draft", Created: d(1), Touched: d(8)},
		{Rel: "p/c.md", Status: "ready", Touched: time.Date(2026, 11, 1, 0, 0, 0, 0, time.Local)},
		{Rel: "p/d.md", Status: plan.Invalid},
		{Rel: "p/0e.md", Status: "draft", Touched: d(8)},
	}
	var got []string
	for _, p := range rank(ps, nil, nil, nil, false) {
		got = append(got, p.Rel)
	}
	if want := []string{"p/d.md", "p/c.md", "p/0e.md", "p/b.md", "p/a.md"}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestPRMarks(t *testing.T) {
	p := plan.Plan{Repo: "o/r", PRs: []string{"1", "o/a#4", "x/b#5", "6"}}
	states := map[string]ghpr.PR{
		ghpr.Key("o/r", "1"):     {State: "OPEN", Checks: "fail", Review: "CHANGES_REQUESTED"},
		ghpr.Key("o/r", "o/a#4"): {State: "MERGED", Checks: "fail", Review: "APPROVED"},
		ghpr.Key("o/r", "x/b#5"): {State: "CLOSED"},
	}
	if got, want := ansi.Strip(prMarks(p, p.PRs, states)), "#1 ● ✗ci changes  a#4 ✓  x/b#5 ✕  #6 …"; got != want {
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
	rs := dragon.itemStyles(true)
	for _, w := range []int{12, 20} { // narrower than the tag needs
		l := list.New([]list.Item{item{p: p, states: states}}, listDelegate(), w, 10)
		for s := range strings.SplitSeq(listBody(l, rs, 0, w, 10), "\n") {
			if ansi.StringWidth(s) > w {
				t.Errorf("width %d: line %q too wide", w, ansi.Strip(s))
			}
		}
	}
	l := list.New([]list.Item{item{p: p, states: states}}, listDelegate(), 72, 10)
	lines := strings.Split(listBody(l, rs, 0, 72, 10), "\n")
	// one row is the whole body: frame top with its section, title, meta, frame bottom
	if len(lines) != 4 || !strings.HasPrefix(ansi.Strip(lines[0]), "╭─ ACTIVE 1 ─") || !strings.HasPrefix(ansi.Strip(lines[3]), "╰─") {
		t.Fatalf("%d lines: %q", len(lines), lines)
	}
	for _, s := range lines {
		if w := ansi.StringWidth(s); w != 72 {
			t.Errorf("width %d != 72: %q", w, ansi.Strip(s))
		}
	}
	if head := ansi.Strip(lines[1]); !strings.HasSuffix(head, "close │") || !strings.Contains(head, "…") {
		t.Errorf("title line %q", head)
	}
	meta := ansi.Strip(lines[2])
	if !strings.Contains(meta, "web/session-timeouts-cleanup  ") || !strings.Contains(meta, "2 merged") || strings.Contains(meta, "checkout") || strings.Contains(meta, "active") {
		t.Errorf("meta line %q", meta)
	}
}

// TestDateColumnAligned: the last-touched date ends in the same column on every row, and rows
// are separated by a blank line.
func TestDateColumnAligned(t *testing.T) {
	now := time.Now()
	mk := func(rel string, back int) list.Item {
		return item{p: plan.Plan{Title: rel, Rel: rel + ".md", Status: "draft", Touched: now.AddDate(0, 0, -back)}}
	}
	items := []list.Item{mk("p/a", 0), mk("p/longer-slug", 3), mk("q/x", 20), mk("p/mid-one", 300)}
	l := list.New(items, listDelegate(), 80, 30)
	lines := strings.Split(listBody(l, dragon.itemStyles(true), 0, 80, 30), "\n")
	end := -1
	for i, d := range []string{"today", "3d ago", "2w ago", "10mo ago"} {
		line := ansi.Strip(lines[2+3*i]) // box top or blank separator, then title and meta per row
		if i > 0 && strings.Trim(ansi.Strip(lines[3*i]), "│ ") != "" {
			t.Fatalf("row %d: no blank line above it: %q", i, ansi.Strip(lines[3*i]))
		}
		at := strings.Index(line, d)
		if at < 0 {
			t.Fatalf("no date %q in %q", d, line)
		}
		if end >= 0 && at+len(d) != end {
			t.Errorf("row %d: date ends at %d, row 0 at %d: %q", i, at+len(d), end, line)
		}
		end = at + len(d)
	}
}

func TestAgo(t *testing.T) {
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.Local)
	for back, want := range map[int]string{0: "today", -2: "today", 1: "1d ago", 13: "13d ago", 14: "2w ago", 59: "8w ago", 60: "2mo ago", 364: "12mo ago", 365: "1y ago", 800: "2y ago"} {
		if got := ago(now.AddDate(0, 0, -back), now); got != want {
			t.Errorf("%d days back: got %q, want %q", back, got, want)
		}
	}
	if got := ago(time.Time{}, now); got != "" {
		t.Errorf("zero: got %q", got)
	}
	for _, s := range []string{"13d ago", "8w ago", "11mo ago", "12mo ago"} {
		if len(s) > dateW {
			t.Errorf("%q is wider than dateW %d", s, dateW)
		}
	}
}

func TestRowPRs(t *testing.T) {
	p := plan.Plan{Repo: "o/r", PRs: []string{"1", "2", "3", "4", "5"}}
	states := map[string]ghpr.PR{
		ghpr.Key("o/r", "1"): {State: "MERGED"},
		ghpr.Key("o/r", "2"): {State: "MERGED"},
		ghpr.Key("o/r", "3"): {State: "CLOSED"},
		ghpr.Key("o/r", "4"): {State: "OPEN", Review: "APPROVED"},
	}
	if got, want := ansi.Strip(rowPRs(p, states)), "2 merged  #4 ● approved  #5 …"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	// the owner is dropped by the whole list, not just the PRs left on the row
	q := plan.Plan{PRs: []string{"a/x#1", "b/y#2"}}
	if got, want := ansi.Strip(rowPRs(q, map[string]ghpr.PR{ghpr.Key("", "a/x#1"): {State: "MERGED"}})), "1 merged  b/y#2 …"; got != want {
		t.Errorf("mixed owners: got %q, want %q", got, want)
	}
	if got := rowPRs(plan.Plan{}, nil); got != "" {
		t.Errorf("no PRs: got %q", got)
	}
}

// TestFitWidth: at fitWidth no row is cut, one column less cuts the widest.
func TestFitWidth(t *testing.T) {
	items := []list.Item{
		item{p: plan.Plan{Title: "A rather long plan title that sets the width", Rel: "p/a.md", Status: "active"}},
		item{p: plan.Plan{Title: "Short", Rel: "project/a-fairly-long-slug.md", Status: "active"}},
	}
	rs := dragon.itemStyles(true)
	l := list.New(items, listDelegate(), 200, 30)
	w := fitWidth(items)
	if body := ansi.Strip(listBody(l, rs, 0, w, 30)); strings.Contains(body, "…") {
		t.Errorf("cut at fitWidth %d:\n%s", w, body)
	}
	if body := ansi.Strip(listBody(l, rs, 0, w-1, 30)); !strings.Contains(body, "…") {
		t.Errorf("nothing cut at %d, fitWidth %d is too wide:\n%s", w-1, w, body)
	}
}

func TestScroll(t *testing.T) {
	mk := func(status string, n int) []list.Item {
		var out []list.Item
		for range n {
			out = append(out, item{p: plan.Plan{Status: status}})
		}
		return out
	}
	items := append(append(mk("active", 2), mk("draft", 5)...), mk("done", 1)...)
	sp := spans(items, true)
	total := sp[len(sp)-1].end
	if total != 27 {
		t.Fatalf("total %d, want 27", total)
	}
	for _, c := range []struct {
		name          string
		sel, top, h   int
		want          int
		wantFn        func(top int) bool
		wantFnMessage string
	}{
		{name: "first row", sel: 0, top: 0, h: 6, want: 0},
		{name: "last row", sel: 7, top: 0, h: 6, want: total - 6},
		{name: "resize clamps", sel: 0, top: 99, h: 6, want: 0},
		{name: "resize clamps to the tail", sel: 7, top: 99, h: 6, want: total - 6},
		{name: "row taller than the body shows its top", sel: 2, top: 0, h: 2, want: sp[2].start},
		{name: "one-line body shows the title, not the blank top line", sel: 4, top: 0, h: 1, want: sp[4].start + 1},
		{name: "mid row keeps its box top line free", sel: 4, top: 0, h: 6, wantFn: func(top int) bool { return top <= sp[4].start && sp[4].end <= top+6 }, wantFnMessage: "row 4 hidden or under the sticky top"},
	} {
		got := scroll(sp, c.sel, c.top, c.h)
		if c.wantFn != nil {
			if !c.wantFn(got) {
				t.Errorf("%s: top %d: %s", c.name, got, c.wantFnMessage)
			}
		} else if got != c.want {
			t.Errorf("%s: got %d, want %d", c.name, got, c.want)
		}
	}
	if got := scroll(nil, 0, 5, 6); got != 0 {
		t.Errorf("empty: got %d", got)
	}
}

// TestSelectionMarkAndMore: the selected title carries a › without colour, and a row cut off at the
// bottom down to its top line becomes "↓ n more" instead of a bare box top or blank line.
func TestSelectionMarkAndMore(t *testing.T) {
	mk := func(title, status string) list.Item {
		return item{p: plan.Plan{Title: title, Rel: "p/" + title + ".md", Status: status}}
	}
	items := []list.Item{mk("a", "active"), mk("b", "draft"), mk("c", "draft"), mk("d", "done")}
	l := list.New(items, listDelegate(), 40, 30)
	l.Select(1)
	rs := dragon.itemStyles(true)
	lines := strings.Split(ansi.Strip(listBody(l, rs, 0, 40, 30)), "\n")
	if lines[1] != "│   a"+strings.Repeat(" ", 34)+"│" || !strings.HasPrefix(lines[5], "│ › b ") || strings.Count(strings.Join(lines, "\n"), "›") != 1 {
		t.Errorf("mark:\n%s", strings.Join(lines, "\n"))
	}
	// spans: a 0-4, b 4-7, c 7-11, d 11-15. Line 7 is c's blank top, line 11 is d's box top.
	for _, c := range []struct {
		h    int
		want string
	}{{8, "│   ↓ 2 more "}, {12, "    ↓ 1 more"}} {
		got := strings.Split(ansi.Strip(listBody(l, rs, 0, 40, c.h)), "\n")
		if last := got[len(got)-1]; len(got) != c.h || !strings.HasPrefix(last, c.want) {
			t.Errorf("h %d: last line %q, want %q", c.h, last, c.want)
		}
	}
	if got := ansi.Strip(listBody(l, rs, 0, 40, 15)); strings.Contains(got, "more") {
		t.Errorf("all rows fit, still says more:\n%s", got)
	}
}

func TestPRMarksNoRepo(t *testing.T) {
	for prs, want := range map[string]string{"o/a#1 o/b#2": "a#1 …  b#2 …", "o/a#1 x/b#2": "o/a#1 …  x/b#2 …"} {
		if got := ansi.Strip(prMarks(plan.Plan{PRs: strings.Fields(prs)}, strings.Fields(prs), nil)); got != want {
			t.Errorf("%s: got %q, want %q", prs, got, want)
		}
	}
}

func TestRankByProject(t *testing.T) {
	d := func(day int) time.Time { return time.Date(2026, 12, day, 0, 0, 0, 0, time.Local) }
	ps := []plan.Plan{
		{Rel: "b/old.md", Project: "b", Status: "active", Touched: d(1)},
		{Rel: "a/x.md", Project: "a", Status: "draft", Touched: d(5)},
		{Rel: "c/y.md", Project: "c", Status: "draft", Touched: d(5)},
		{Rel: "b/new.md", Project: "b", Status: "draft", Touched: d(9)},
		{Rel: "a/z.md", Project: "a", Status: "active", Touched: d(2)},
	}
	var got []string
	for _, p := range rank(ps, nil, nil, nil, true) {
		got = append(got, p.Rel)
	}
	// b holds the newest plan; a and c tie on newest and go by name; status first inside a project.
	if want := []string{"b/old.md", "b/new.md", "a/z.md", "a/x.md", "c/y.md"}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// TestProjectBoxes: by project, rows sit in one box per project, show the slug and their status.
func TestProjectBoxes(t *testing.T) {
	setTheme(dragon)
	items := []list.Item{
		item{p: plan.Plan{Title: "One", Slug: "one", Rel: "web/one.md", Project: "web", Status: "active"}, byProject: true},
		item{p: plan.Plan{Title: "Two", Slug: "two", Rel: "web/two.md", Project: "web", Status: "draft"}, byProject: true},
		item{p: plan.Plan{Title: "Three", Slug: "three", Rel: "api/three.md", Project: "api", Status: "ready"}, byProject: true},
	}
	l := list.New(items, listDelegate(), 80, 30)
	body := ansi.Strip(listBody(l, dragon.itemStyles(true), 0, 80, 30))
	for _, want := range []string{"╭─ web 2 ", "╭─ api 1 ", "│     one    active ", "│     two    draft  ", "│     three  ready  "} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q in\n%s", want, body)
		}
	}
	if w := fitWidth(items); strings.Contains(ansi.Strip(listBody(l, dragon.itemStyles(true), 0, w, 30)), "…") {
		t.Errorf("fitWidth %d cuts a row", w)
	}
}

// The label is styled before it is truncated, so its visible width must still fit the box.
func TestSectionLabelFits(t *testing.T) {
	items := []list.Item{item{p: plan.Plan{Title: "One", Rel: "a-long-project-name/one.md", Project: "a-long-project-name"}, byProject: true}}
	for _, max := range []int{0, 5, 12, 40} {
		got := sectionLabel(items, "a-long-project-name", max)
		if w := ansi.StringWidth(got); w > max {
			t.Errorf("max %d: width %d, %q", max, w, ansi.Strip(got))
		}
	}
	if got := ansi.Strip(sectionLabel(items, "a-long-project-name", 40)); got != " a-long-project-name 1 " {
		t.Errorf("label %q", got)
	}
}
