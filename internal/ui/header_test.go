package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hionay/underway/internal/ghpr"
	"github.com/hionay/underway/internal/launch"
	"github.com/hionay/underway/internal/plan"
	"github.com/hionay/underway/internal/run"
	"github.com/hionay/underway/internal/tag"
	"github.com/hionay/underway/internal/transcript"
)

// TestKeepStateOnFailure: a failed fetch keeps a known state and marks it kept; a good answer
// clears that. A PR never answered well takes the Unknown.
func TestKeepStateOnFailure(t *testing.T) {
	_, cfg := setup(t)
	m := New(cfg, &run.Fake{Fn: func(string, []string) ([]byte, error) { return nil, nil }})
	known, fresh := ghpr.Key("o/r", "1"), ghpr.Key("o/r", "2")
	m.states[known] = ghpr.PR{State: "OPEN", Checks: "fail"}
	m.states[fresh] = ghpr.PR{State: pending}
	answer := func(k string, pr ghpr.PR) {
		tm, _ := m.Update(stateMsg{m.sgen, k, pr})
		m = tm.(Model)
	}
	answer(known, ghpr.PR{State: ghpr.Unknown, Err: "gh: HTTP 401"})
	answer(fresh, ghpr.PR{State: ghpr.Unknown, Err: "gh timed out after 15s"})
	if m.prErr[known] != "gh: HTTP 401" || m.prErr[fresh] != "gh timed out after 15s" {
		t.Errorf("prErr after failure: %v", m.prErr)
	}
	if got := m.states[known]; got.State != "OPEN" || got.Checks != "fail" || !m.kept[known] {
		t.Errorf("known after failure: %+v kept=%v", got, m.kept[known])
	}
	if m.states[fresh].State != ghpr.Unknown || m.kept[fresh] {
		t.Errorf("fresh after failure: %+v kept=%v", m.states[fresh], m.kept[fresh])
	}
	answer(known, ghpr.PR{State: "MERGED"})
	if _, ok := m.prErr[known]; ok {
		t.Error("a good answer kept the error")
	}
	if m.states[known].State != "MERGED" || m.kept[known] || m.seen[known].IsZero() {
		t.Errorf("known after a good answer: %+v kept=%v seen=%v", m.states[known], m.kept[known], m.seen[known])
	}
}

// ghCalls runs cmd and returns the PR numbers gh was asked about.
func ghCalls(f *run.Fake, cmd tea.Cmd) []string {
	runCmd(cmd)
	var prs []string
	for _, c := range f.Calls() {
		if rest, ok := strings.CutPrefix(c, "gh pr view "); ok {
			prs = append(prs, strings.Fields(rest)[0])
		}
	}
	slices.Sort(prs)
	return prs
}

// TestRefreshKeepsStates: R refetches every PR without clearing what is shown.
func TestRefreshKeepsStates(t *testing.T) {
	_, cfg := setup(t)
	f := &run.Fake{Fn: func(string, []string) ([]byte, error) { return nil, nil }}
	m := New(cfg, f)
	m.plans = []plan.Plan{{Rel: "alpha/a.md", Repo: "o/r", PRs: []string{"1", "2"}}}
	m.states[ghpr.Key("o/r", "1")] = ghpr.PR{State: "MERGED"}
	m.states[ghpr.Key("o/r", "2")] = ghpr.PR{State: "OPEN"}
	m, cmd := press(m, "R")
	if m.states[ghpr.Key("o/r", "1")].State != "MERGED" {
		t.Errorf("R cleared states: %+v", m.states)
	}
	if got := ghCalls(f, cmd); !slices.Equal(got, []string{"1", "2"}) {
		t.Errorf("R fetched %v, want [1 2]", got)
	}
}

// TestTickRefetches: the minute tick retries a kept state even when it is final, and a closed PR,
// which can be reopened.
func TestTickRefetches(t *testing.T) {
	_, cfg := setup(t)
	f := &run.Fake{Fn: func(string, []string) ([]byte, error) { return nil, nil }}
	m := New(cfg, f)
	m.plans = []plan.Plan{{Rel: "alpha/a.md", Repo: "o/r", PRs: []string{"1", "2", "3"}}}
	m.states[ghpr.Key("o/r", "1")] = ghpr.PR{State: "MERGED"}
	m.states[ghpr.Key("o/r", "2")] = ghpr.PR{State: "CLOSED"}
	m.states[ghpr.Key("o/r", "3")] = ghpr.PR{State: "MERGED"}
	m.kept[ghpr.Key("o/r", "1")] = true
	_, cmd := m.Update(prTickMsg{})
	if got := ghCalls(f, cmd); !slices.Equal(got, []string{"1", "2"}) {
		t.Errorf("tick fetched %v, want [1 2]", got)
	}
}

func TestPRStatus(t *testing.T) {
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.Local)
	keys := []string{"a", "b"}
	for _, c := range []struct {
		name   string
		states map[string]ghpr.PR
		seen   map[string]time.Time
		kept   map[string]bool
		errs   map[string]string
		want   string
	}{
		{"loading", map[string]ghpr.PR{"a": {State: "OPEN"}, "b": {State: pending}}, nil, nil, nil, "PRs 1/2"},
		{"loading wins", map[string]ghpr.PR{"a": {State: "OPEN"}, "b": {State: pending}}, map[string]time.Time{"a": now.Add(-8 * time.Minute)}, map[string]bool{"a": true}, nil, "PRs 1/2"},
		{"stale", map[string]ghpr.PR{"a": {State: "OPEN"}, "b": {State: "OPEN"}}, map[string]time.Time{"a": now.Add(-8 * time.Minute), "b": now.Add(-3 * time.Minute)}, map[string]bool{"a": true, "b": true}, nil, "PRs 8m old"},
		{"under 2m", map[string]ghpr.PR{"a": {State: "OPEN"}, "b": {State: "OPEN"}}, map[string]time.Time{"a": now.Add(-90 * time.Second)}, map[string]bool{"a": true}, nil, ""},
		{"hours", map[string]ghpr.PR{"a": {State: "OPEN"}, "b": {State: "OPEN"}}, map[string]time.Time{"a": now.Add(-130 * time.Minute)}, map[string]bool{"a": true}, nil, "PRs 2h old"},
		{"current", map[string]ghpr.PR{"a": {State: "OPEN"}, "b": {State: ghpr.Unknown}}, nil, nil, nil, ""},
		{"unknown with why", map[string]ghpr.PR{"a": {State: "OPEN"}, "b": {State: ghpr.Unknown}}, nil, nil, map[string]string{"b": "gh: HTTP 401"}, "PRs ? gh: HTTP 401"},
		{"kept with why beats age", map[string]ghpr.PR{"a": {State: "OPEN"}, "b": {State: "OPEN"}}, map[string]time.Time{"a": now.Add(-8 * time.Minute)}, map[string]bool{"a": true}, map[string]string{"a": "gh timed out after 15s"}, "PRs ? gh timed out after 15s"},
		{"first key's why", map[string]ghpr.PR{"a": {State: ghpr.Unknown}, "b": {State: ghpr.Unknown}}, nil, nil, map[string]string{"a": "one", "b": "two"}, "PRs ? one"},
		{"loading beats why", map[string]ghpr.PR{"a": {State: ghpr.Unknown}, "b": {State: pending}}, nil, nil, map[string]string{"a": "one"}, "PRs 1/2"},
		{"stale why of a good state ignored", map[string]ghpr.PR{"a": {State: "OPEN"}, "b": {State: "OPEN"}}, nil, nil, map[string]string{"a": "old"}, ""},
	} {
		if got := prStatus(keys, c.states, c.seen, c.kept, c.errs, now); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// TestHeaderNeedsYou: the list header counts plans with a needs-you tag, and says nothing at 0.
func TestHeaderNeedsYou(t *testing.T) {
	_, cfg := setup(t)
	m := New(cfg, &run.Fake{Fn: func(string, []string) ([]byte, error) { return nil, nil }})
	it := func(status string) list.Item {
		return item{plan.Plan{Rel: status + ".md", Status: status}, m.states, m.panes, m.status, m.ended, false, nil, 0}
	}
	m.list.SetItems([]list.Item{it(plan.Invalid), it(plan.Invalid), it("draft")})
	if got := ansi.Strip(m.header(100, "")); !strings.Contains(got, "2 need you · 3 plans") {
		t.Errorf("header %q lacks the need count", got)
	}
	m.list.SetItems([]list.Item{it("draft")})
	if got := ansi.Strip(m.header(100, "")); strings.Contains(got, "need you") {
		t.Errorf("header %q shows a need count at 0", got)
	}
}

func TestHeaderStaleSkills(t *testing.T) {
	_, cfg := setup(t)
	m := New(cfg, &run.Fake{Fn: func(string, []string) ([]byte, error) { return nil, nil }})
	if strings.Contains(ansi.Strip(m.header(120, "")), "install-skills") {
		t.Error("hint shown without stale skills")
	}
	m.StaleSkills = true
	if got := ansi.Strip(m.header(120, "")); !strings.Contains(got, "skills missing: underway install-skills") {
		t.Errorf("header: %q", got)
	}
}

func TestHeaderNarrowCrumb(t *testing.T) {
	_, cfg := setup(t)
	m := New(cfg, &run.Fake{Fn: func(string, []string) ([]byte, error) { return nil, nil }})
	for _, w := range []int{5, 8, 20} {
		if got := ansi.StringWidth(m.header(w, "by project")); got > w {
			t.Errorf("width %d: header is %d wide", w, got)
		}
	}
}

// TestDetailShowsPRError: a failed fetch shows its reason under the detail view's PR line.
func TestDetailShowsPRError(t *testing.T) {
	_, cfg := setup(t)
	m := loaded(t, cfg, "alpha/active.md")
	m, _ = press(m, "enter")
	if m.detail == nil {
		t.Fatal("detail did not open")
	}
	k1, k2 := ghpr.Key("o/r", "1"), ghpr.Key("o/r", "2")
	m.states[k1] = ghpr.PR{State: "OPEN"}
	for k, pr := range map[string]ghpr.PR{
		k1: {State: ghpr.Unknown, Err: "gh timed out after 15s"},
		k2: {State: ghpr.Unknown, Err: "gh: HTTP 401: Bad credentials"},
	} {
		tm, _ := m.Update(stateMsg{m.sgen, k, pr})
		m = tm.(Model)
	}
	c := ansi.Strip(m.detail.GetContent())
	for _, want := range []string{"#1 (last check failed: gh timed out after 15s)", "#2 ? gh: HTTP 401: Bad credentials"} {
		if !strings.Contains(c, want) {
			t.Errorf("missing %q in:\n%s", want, c)
		}
	}
}

func TestContextSize(t *testing.T) {
	_, cfg := setup(t)
	cfg.HandoverTokens = 150000
	m := loaded(t, cfg, "alpha/active.md")
	m, _ = press(m, "enter")
	label := m.cur.Label()

	tm, _ := m.Update(ctxMsg{tokens: map[string]int{label: 142000}})
	m = tm.(Model)
	if c := ansi.Strip(m.detail.GetContent()); !strings.Contains(c, "context 142k / 150k") {
		t.Errorf("no context header in:\n%s", c)
	}
	if got := m.inputs().Tokens[label]; got != 142000 {
		t.Errorf("tokens %d", got)
	}
	if got := (item{p: m.cur, tokens: m.tokens, limit: 150000}).need(); got == "hand over" {
		t.Errorf("142k is under the limit, got %q", got)
	}

	tm, _ = m.Update(ctxMsg{tokens: map[string]int{label: 150000}})
	m = tm.(Model)
	it := item{p: m.cur, tokens: m.tokens, limit: 150000, status: map[string]string{label: "active"}}
	if got := it.need(); got != "hand over" {
		t.Errorf("at the limit: got %q, want hand over", got)
	}
	if got := ansi.Strip(it.ctx()); got != "150k" {
		t.Errorf("row column %q", got)
	}
	if (item{p: m.cur}).ctx() != "" {
		t.Error("a plan with no known size must have no column")
	}

	cfg.HandoverTokens = 0 // off: no refresh and no header limit
	m.cfg = cfg
	if m.ctxRefresh() != nil {
		t.Error("ctxRefresh must do nothing when handover_tokens is 0")
	}
}

func TestCtxRefreshReadsOpenPanes(t *testing.T) {
	_, cfg := setup(t)
	cfg.HandoverTokens = 150000
	home, co := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	cfg.Projects = map[string]string{"alpha": co}
	m := loaded(t, cfg, "alpha/active.md")
	var p plan.Plan
	for _, x := range m.plans {
		if x.Rel == "alpha/active.md" {
			p = x
		}
	}
	wt := launch.Worktree(co, p.Slug)
	// an empty answer still clears the size of a pane that just closed
	if msg := m.ctxRefresh()().(ctxMsg); len(msg.tokens) != 0 {
		t.Fatalf("no pane yet: got %v", msg.tokens)
	}
	m.panes[p.Label()] = "b1"
	if msg := m.ctxRefresh()().(ctxMsg); len(msg.tokens) != 0 {
		t.Fatalf("no worktree yet: got %v", msg.tokens)
	}
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}
	proj := filepath.Join(home, ".claude", "projects", transcript.Escape(wt))
	os.MkdirAll(proj, 0o755)
	os.WriteFile(filepath.Join(proj, "s.jsonl"), []byte(`{"type":"assistant","message":{"usage":{"input_tokens":151000}}}`+"\n"), 0o644)
	msg, ok := m.ctxRefresh()().(ctxMsg)
	if !ok || msg.tokens[p.Label()] != 151000 {
		t.Fatalf("got %#v", msg)
	}
	tm, _ := m.Update(msg)
	m = tm.(Model)
	if got := m.inputs(); tag.Need(p, tag.Inputs{States: got.States, Status: map[string]string{p.Project + "/" + p.Slug: "active"}, Tokens: got.Tokens, Limit: got.Limit}) != "hand over" && p.Status == "active" {
		t.Error("an active plan over the limit must be tagged hand over")
	}
}

// The sizes read at startup are a baseline: an agent already over the limit must not alert,
// one that crosses the limit later must.
func TestContextBaselineIsSilent(t *testing.T) {
	_, cfg := setup(t)
	cfg.HandoverTokens = 150000
	m := New(cfg, &run.Fake{Fn: func(string, []string) ([]byte, error) { return nil, nil }})
	m.plans = []plan.Plan{{Rel: "alpha/a.md", Project: "alpha", Slug: "a", Status: "active"}}
	m.status = map[string]string{"alpha/a": "active"}
	m.notify() // the first tag, with no size known yet
	alerts := func(tokens int) bool {
		t.Helper()
		tm, cmd := m.Update(ctxMsg{tokens: map[string]int{"alpha/a": tokens}})
		m = tm.(Model)
		return cmd != nil && strings.Contains(fmt.Sprint(drain(cmd)), "hand over")
	}
	if alerts(200000) {
		t.Error("alert for a size read at startup")
	}
	if got := m.tags["alpha/a.md"]; got != "hand over" {
		t.Errorf("baseline tag %q, want hand over", got)
	}
	alerts(1000)
	if !alerts(160000) {
		t.Error("no alert when a later read crosses the limit")
	}
}

// drain runs cmd and any batch inside it, returning the messages.
func drain(cmd tea.Cmd) []tea.Msg {
	var out []tea.Msg
	var walk func(tea.Cmd)
	walk = func(c tea.Cmd) {
		if c == nil {
			return
		}
		switch v := c().(type) {
		case tea.BatchMsg:
			for _, x := range v {
				walk(x)
			}
		default:
			out = append(out, v)
		}
	}
	walk(cmd)
	return out
}

// After a handover the old session's transcript is the newest until the new one writes: it must not count.
func TestCtxRefreshIgnoresOldSessionAfterHandover(t *testing.T) {
	_, cfg := setup(t)
	cfg.HandoverTokens = 150000
	home, co := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	cfg.Projects = map[string]string{"alpha": co}
	m := loaded(t, cfg, "alpha/active.md")
	var p plan.Plan
	for _, x := range m.plans {
		if x.Rel == "alpha/active.md" {
			p = x
		}
	}
	wt := launch.Worktree(co, p.Slug)
	proj := filepath.Join(home, ".claude", "projects", transcript.Escape(wt))
	os.MkdirAll(wt, 0o755)
	os.MkdirAll(proj, 0o755)
	old := filepath.Join(proj, "old.jsonl")
	os.WriteFile(old, []byte(`{"type":"assistant","message":{"usage":{"input_tokens":170000}}}`+"\n"), 0o644)
	m.panes[p.Label()] = "b1"
	m.tokens[p.Label()] = 170000

	tm, _ := m.Update(handMsg{p.Label(), doneMsg{info: "handed over"}})
	m = tm.(Model)
	if _, ok := m.tokens[p.Label()]; ok {
		t.Error("the handover must clear the old size at once")
	}
	if msg := m.ctxRefresh()().(ctxMsg); len(msg.tokens) != 0 {
		t.Errorf("old transcript counted: %v", msg.tokens)
	}
	time.Sleep(10 * time.Millisecond)
	fresh := filepath.Join(proj, "new.jsonl")
	os.WriteFile(fresh, []byte(`{"type":"assistant","message":{"usage":{"input_tokens":9000}}}`+"\n"), 0o644)
	if msg := m.ctxRefresh()().(ctxMsg); msg.tokens[p.Label()] != 9000 {
		t.Errorf("new session not read: %v", msg.tokens)
	}
}

// A long PR reason must give way to the rest of the header, not evict it: seen in a real terminal.
func TestHeaderLongPRReasonKeepsTheRest(t *testing.T) {
	_, cfg := setup(t)
	m := loaded(t, cfg, "alpha/active.md")
	for _, p := range m.plans { // every PR has answered, and failed
		for _, pr := range p.PRs {
			k := ghpr.Key(p.Repo, pr)
			m.states[k] = ghpr.PR{State: ghpr.Unknown, Err: "x"}
			m.prErr[k] = "gh: HTTP 401: Bad credentials (https://api.github.com/graphql) and more words here"
		}
	}
	m.StaleSkills = true
	for _, w := range []int{90, 100, 130} {
		h := ansi.Strip(m.header(w, ""))
		if ansi.StringWidth(h) > w {
			t.Errorf("w=%d: header is %d wide", w, ansi.StringWidth(h))
		}
		if !strings.Contains(h, "plans") || !strings.Contains(h, "skills missing") {
			t.Errorf("w=%d: the rest of the header was dropped: %q", w, h)
		}
		if !strings.Contains(h, "PRs ? gh") {
			t.Errorf("w=%d: the PR reason is gone: %q", w, h)
		}
	}
	if h := ansi.Strip(m.header(130, "")); !strings.Contains(h, "…") && !strings.Contains(h, "words here") {
		t.Errorf("neither cut nor whole: %q", h)
	}
	// too narrow even for the cut reason: the right side is dropped, never overflowed
	if h := ansi.Strip(m.header(20, "")); ansi.StringWidth(h) > 20 {
		t.Errorf("w=20: %q", h)
	}
}

// Only Claude writes the transcripts read here: under another agent the newest one is an old session's.
func TestCtxRefreshSkipsOtherAgents(t *testing.T) {
	_, cfg := setup(t)
	home, co := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	cfg.Projects = map[string]string{"alpha": co}
	m := loaded(t, cfg, "alpha/active.md")
	wt := launch.Worktree(co, "active")
	proj := filepath.Join(home, ".claude", "projects", transcript.Escape(wt))
	os.MkdirAll(wt, 0o755)
	os.MkdirAll(proj, 0o755)
	os.WriteFile(filepath.Join(proj, "s.jsonl"), []byte(`{"type":"assistant","message":{"usage":{"input_tokens":170000}}}`+"\n"), 0o644)
	for label, want := range map[string]int{"alpha/active": 1, "alpha/active@agy": 0} {
		clear(m.panes)
		m.panes[label] = "b1"
		if msg := m.ctxRefresh()().(ctxMsg); len(msg.tokens) != want {
			t.Errorf("%s: got %v, want %d sizes", label, msg.tokens, want)
		}
	}
}

// TestHeaderVersion: the list and help screens show the version, which gives way before the
// right side does.
func TestHeaderVersion(t *testing.T) {
	_, cfg := setup(t)
	m := loaded(t, cfg, "alpha/active.md")
	m.Version = "v1.2.3"
	if h := ansi.Strip(m.header(80, "")); !strings.HasPrefix(h, "underway v1.2.3 ") || !strings.Contains(h, "plans") || ansi.StringWidth(h) != 80 {
		t.Errorf("list: %q", h)
	}
	if h := ansi.Strip(m.header(80, "by project")); !strings.HasPrefix(h, "underway v1.2.3 › by project ") || ansi.StringWidth(h) != 80 {
		t.Errorf("by project: %q", h)
	}
	d, _ := press(m, "enter")
	if h := ansi.Strip(d.header(80, "alpha/active")); !strings.HasPrefix(h, "underway › alpha/active") || strings.Contains(h, "v1.2.3") {
		t.Errorf("detail: %q", h)
	}
	m.Version = ""
	full := len([]rune(strings.Join(strings.Fields(ansi.Strip(m.header(80, ""))), " "))) + 1 // two columns between the sides
	m.Version = "v1.2.3"
	if h := ansi.Strip(m.header(full, "")); strings.Contains(h, "v1.2.3") || !strings.Contains(h, "plans") {
		t.Errorf("narrow: %q", h)
	}
	m, _ = press(m, "?")
	if v := ansi.Strip(m.View().Content); !strings.Contains(v, "underway v1.2.3") {
		t.Errorf("help:\n%s", v)
	}
}
