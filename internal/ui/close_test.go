package ui

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hionay/underway/internal/launch"
	"github.com/hionay/underway/internal/plan"
)

// TestCloseRetrySkip: after a failed step, enter does nothing, c retries it and s skips it.
func TestCloseRetrySkip(t *testing.T) {
	failA := true
	steps := []launch.Step{
		{Cmd: "a", Run: func(context.Context) error {
			if failA {
				failA = false
				return errors.New("a failed")
			}
			return nil
		}},
		{Cmd: "b", Run: func(context.Context) error { return errors.New("b failed") }},
	}
	c := &closing{p: plan.Plan{Slug: "s"}, steps: steps}
	m := Model{closing: c}
	press := func(k tea.KeyPressMsg) {
		t.Helper()
		next, cmd := m.Update(k)
		m = next.(Model)
		if cmd != nil && c.busy {
			next, _ = m.Update(cmd())
			m = next.(Model)
		}
	}
	enter := tea.KeyPressMsg{Code: tea.KeyEnter}
	key := func(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Text: string(r)} }

	press(enter)
	if c.next != 0 || c.err == nil {
		t.Fatalf("a should fail: next %d err %v", c.next, c.err)
	}
	press(enter)
	if c.next != 0 || c.err == nil {
		t.Fatalf("enter after a failure must not run: next %d err %v", c.next, c.err)
	}
	press(key('c'))
	if c.next != 1 || c.err != nil {
		t.Fatalf("c should retry a: next %d err %v", c.next, c.err)
	}
	press(key('s'))
	if c.next != 1 {
		t.Fatalf("s with no failure must not skip: next %d", c.next)
	}
	press(enter)
	if c.err == nil {
		t.Fatal("b should fail")
	}
	press(key('s'))
	if m.closing != nil || m.footer != "finished s" {
		t.Fatalf("s should skip b and finish: closing %v footer %q", m.closing, m.footer)
	}
}

// TestCloseTwice: a second checklist, from c pressed twice, must not replace the one whose step
// is running, and a step's result counts only for the checklist that ran it.
func TestCloseTwice(t *testing.T) {
	ran := 0
	steps := []launch.Step{
		{Cmd: "a", Run: func(context.Context) error { ran++; return nil }},
		{Cmd: "b", Run: func(context.Context) error { return nil }},
	}
	update := func(m Model, msg tea.Msg) (Model, tea.Cmd) {
		next, cmd := m.Update(msg)
		return next.(Model), cmd
	}
	open := stepsMsg{plan.Plan{Slug: "s"}, steps}
	m, _ := update(Model{}, open)
	first := m.closing
	m, step := update(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	m, _ = update(m, open)
	if m.closing != first || !m.closing.busy {
		t.Fatal("the second checklist replaced the running one")
	}
	done := step()
	m, _ = update(m, done)
	if ran != 1 || first.next != 1 || first.busy {
		t.Errorf("ran %d, next %d, busy %v", ran, first.next, first.busy)
	}

	m.closing = &closing{steps: steps}
	if m, _ = update(m, done); m.closing.next != 0 {
		t.Error("another checklist's step was counted")
	}
	m.closing = nil
	update(m, done) // must not panic
}

// TestStatusOnlyNote: setting done or dropped says what stays behind and which key cleans it up,
// and a done plan with a worktree left still offers that key.
func TestStatusOnlyNote(t *testing.T) {
	_, cfg := setup(t)
	view := func(m Model) string { return strings.Join(strings.Fields(ansi.Strip(m.View().Content)), " ") }
	const note = "Status only"
	m := loaded(t, cfg, "alpha/active.md")
	if d, _ := press(m, "d"); strings.Contains(view(d), note) {
		t.Errorf("nothing left behind, but the popup warns:\n%s", view(d))
	}
	for k, want := range map[string]bool{"d": true, "x": true, "u": false, "r": false} {
		if p, _ := press(m, k); strings.Contains(view(p), "A shows done and dropped plans.") != want {
			t.Errorf("%s: popup mentions A = %v:\n%s", k, !want, view(p))
		}
	}

	if err := os.MkdirAll(launch.Worktree(cfg.Projects["alpha"], "active"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"d", "x"} {
		p, _ := press(m, k)
		if v := view(p); !strings.Contains(v, note+": its worktree stays.") || !strings.Contains(v, "c (finish) cleans up afterwards") {
			t.Errorf("%s: no note:\n%s", k, v)
		}
	}
	if r, _ := press(m, "u"); strings.Contains(view(r), note) {
		t.Errorf("draft warns:\n%s", view(r))
	}

	p := m.list.SelectedItem().(item).p
	p.Status = "done"
	if got := hintLine(m.hints(p)); !strings.HasPrefix(got, "c finish") {
		t.Errorf("done with a worktree: hints %q", got)
	}
}
