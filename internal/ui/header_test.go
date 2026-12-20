package ui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hionay/underway/internal/ghpr"
	"github.com/hionay/underway/internal/plan"
	"github.com/hionay/underway/internal/run"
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

// TestTickRefetchesKept: the minute tick retries a kept state even when it is final.
func TestTickRefetchesKept(t *testing.T) {
	_, cfg := setup(t)
	f := &run.Fake{Fn: func(string, []string) ([]byte, error) { return nil, nil }}
	m := New(cfg, f)
	m.plans = []plan.Plan{{Rel: "alpha/a.md", Repo: "o/r", PRs: []string{"1", "2"}}}
	m.states[ghpr.Key("o/r", "1")] = ghpr.PR{State: "MERGED"}
	m.states[ghpr.Key("o/r", "2")] = ghpr.PR{State: "CLOSED"}
	m.kept[ghpr.Key("o/r", "1")] = true
	_, cmd := m.Update(prTickMsg{})
	if got := ghCalls(f, cmd); !slices.Equal(got, []string{"1"}) {
		t.Errorf("tick fetched %v, want [1]", got)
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
		return item{plan.Plan{Rel: status + ".md", Status: status}, m.states, m.panes, m.status, m.ended, false}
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
