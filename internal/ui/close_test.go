package ui

import (
	"context"
	"errors"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/hionay/plandeck/internal/launch"
	"github.com/hionay/plandeck/internal/plan"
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
	if m.closing != nil || m.footer != "closed s" {
		t.Fatalf("s should skip b and finish: closing %v footer %q", m.closing, m.footer)
	}
}
