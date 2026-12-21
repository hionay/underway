package ui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hionay/underway/internal/config"
	"github.com/hionay/underway/internal/launch"
	"github.com/hionay/underway/internal/plan"
)

// TestConfirmSurvivesMessages: a result arriving while a confirm is open must not hide it.
func TestConfirmSurvivesMessages(t *testing.T) {
	root, cfg := setup(t)
	m := loaded(t, cfg, "alpha/active.md")
	m, _ = press(m, "d")
	tm, _ := m.Update(infoMsg{info: "x"})
	m = tm.(Model)
	if v := ansi.Strip(m.View().Content); !strings.Contains(v, "Set done?") {
		t.Errorf("prompt gone:\n%s", v)
	}
	_, cmd := press(m, "y")
	if cmd == nil {
		t.Fatal("y: no write")
	}
	cmd()
	if p, err := plan.Load(root, m.cur.Path); err != nil || p.Status != "done" {
		t.Errorf("status %q, %v", p.Status, err)
	}
}

// TestPopupFits: every prompt stays inside the window and keeps its hint.
func TestPopupFits(t *testing.T) {
	_, cfg := setup(t)
	long := strings.Repeat("/a/very/long/path ", 20)
	prompts := []struct {
		name, hint string
		open       func(m Model) Model
	}{
		{"status", "cancels", func(m Model) Model { m, _ = press(m, "x"); return m }},
		{"quit", "cancels", func(m Model) Model {
			m.handing["alpha/active"] = true
			m, _ = press(m, "q")
			return m
		}},
		{"checklist", "leave", func(m Model) Model {
			done := launch.Step{Cmd: "git worktree remove " + long}
			m.closing = &closing{p: m.cur, steps: []launch.Step{done, done, {Cmd: "git branch -d x"}}, next: 2, err: errors.New(long)}
			return m
		}},
		{"new plan", "esc", func(m Model) Model { m, _ = press(m, "n"); return m }},
		{"args", "esc", func(m Model) Model {
			tm, _ := m.Update(argsMsg{p: plan.Plan{Slug: "active"}, ag: config.Agent{Name: config.Claude}})
			return tm.(Model)
		}},
		{"picker", "esc", func(m Model) Model {
			m.withCheckout(plan.Plan{Project: "beta", Repo: "o/r"}, nil)
			return m
		}},
	}
	for _, size := range [][2]int{{160, 40}, {80, 24}, {40, 12}} {
		for _, p := range prompts {
			m := loaded(t, cfg, "alpha/active.md")
			tm, _ := m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			m = p.open(tm.(Model))
			if !m.prompting() {
				t.Fatalf("%s: no prompt", p.name)
			}
			v := ansi.Strip(m.View().Content)
			lines := strings.Split(v, "\n")
			if len(lines) > size[1] {
				t.Errorf("%s %v: %d lines", p.name, size, len(lines))
			}
			for _, l := range lines {
				if w := ansi.StringWidth(l); w > size[0] {
					t.Errorf("%s %v: line %d wide: %q", p.name, size, w, l)
				}
			}
			if !strings.Contains(v, p.hint) || !strings.Contains(v, "╰") {
				t.Errorf("%s %v: hint %q or bottom border missing:\n%s", p.name, size, p.hint, v)
			}
			if p.name == "checklist" && !strings.Contains(v, "git branch -d x") {
				t.Errorf("%s %v: current step hidden:\n%s", p.name, size, v)
			}
		}
	}
}

// TestPopupReplaces: a form opening over a confirm drops it, so a later y changes nothing.
func TestPopupReplaces(t *testing.T) {
	_, cfg := setup(t)
	m := loaded(t, cfg, "alpha/active.md")
	m, _ = press(m, "d")
	tm, _ := m.Update(argsMsg{p: m.cur, ag: config.Agent{Name: config.Claude}})
	m = tm.(Model)
	if m.form == nil {
		t.Fatal("no form")
	}
	tm, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m, cmd := press(tm.(Model), "y"); cmd != nil || m.prompting() {
		t.Errorf("y after esc: cmd %v, prompting %v", cmd != nil, m.prompting())
	}
}

// TestPopupIgnoresMouse: the wheel and clicks leave the list alone under a prompt.
func TestPopupIgnoresMouse(t *testing.T) {
	_, cfg := setup(t)
	m := loaded(t, cfg, "alpha/active.md")
	m, _ = press(m, "d")
	i := m.list.Index()
	for _, msg := range []tea.Msg{
		tea.MouseWheelMsg{Button: tea.MouseWheelDown},
		tea.MouseClickMsg{Button: tea.MouseLeft, X: 4, Y: 2},
	} {
		tm, _ := m.Update(msg)
		m = tm.(Model)
	}
	if m.list.Index() != i || m.detail != nil || m.confirm != "done" {
		t.Errorf("index %d -> %d, detail %v, confirm %q", i, m.list.Index(), m.detail != nil, m.confirm)
	}
}

// TestPopupKeepsErrors: in a small window a long command or a wrapped validation error must
// not push the reason for a failure out of the box.
func TestPopupKeepsErrors(t *testing.T) {
	_, cfg := setup(t)
	small := func() Model {
		m := loaded(t, cfg, "alpha/active.md")
		tm, _ := m.Update(tea.WindowSizeMsg{Width: 40, Height: 12})
		return tm.(Model)
	}

	m := small()
	cmd := "git -C /Users/me/Projects/app worktree remove /Users/me/Projects/app/.claude/worktrees/my-slug"
	m.closing = &closing{p: m.cur, steps: []launch.Step{{Cmd: cmd}}, err: errors.New("exit status 128: fatal: dirty")}
	if v := ansi.Strip(m.View().Content); !strings.Contains(v, "dirty") {
		t.Errorf("checklist error hidden:\n%s", v)
	}

	m = small()
	var feed func(msg tea.Msg)
	feed = func(msg tea.Msg) {
		tm, cmd := m.Update(msg)
		m = tm.(Model)
		for _, next := range runCmd(cmd) {
			feed(next)
		}
	}
	feed(tea.KeyPressMsg{Code: 'n', Text: "n"})
	feed(tea.KeyPressMsg{Code: tea.KeyEnter}) // the project is filled in
	for _, r := range "active" {
		feed(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	feed(tea.KeyPressMsg{Code: tea.KeyEnter})
	v := ansi.Strip(m.View().Content)
	for _, want := range []string{"alpha/active exists", "edits it)", "> active"} {
		if !strings.Contains(v, want) {
			t.Errorf("form error: missing %q in:\n%s", want, v)
		}
	}
}

// TestConfirmFollowsHiddenPlan: a plan set done under an open confirm leaves the list, and the
// box must still show its new status.
func TestConfirmFollowsHiddenPlan(t *testing.T) {
	_, cfg := setup(t)
	m := loaded(t, cfg, "alpha/active.md")
	m, _ = press(m, "x")
	if err := plan.SetStatus(m.cur.Path, "done"); err != nil {
		t.Fatal(err)
	}
	ps, err := plan.List(m.root, "*", false)
	if err != nil {
		t.Fatal(err)
	}
	tm, _ := m.Update(plansMsg{gen: m.gen, plans: ps})
	if v := ansi.Strip(tm.(Model).View().Content); !strings.Contains(v, "done → dropped") {
		t.Errorf("stale status:\n%s", v)
	}
}

// TestAnswerFits: a long question must not push the answer's input out of a small window, and
// comes back whole when the window grows.
func TestAnswerFits(t *testing.T) {
	root, cfg := setup(t)
	q := strings.Repeat("should the retry limit stay at three or go to five ", 4) + "really?"
	if err := plan.AppendLog(filepath.Join(root, "alpha", "active.md"), time.Now(), "ASK: "+q); err != nil {
		t.Fatal(err)
	}
	m := loaded(t, cfg, "alpha/active.md")
	var feed func(msg tea.Msg)
	feed = func(msg tea.Msg) {
		tm, cmd := m.Update(msg)
		m = tm.(Model)
		for _, next := range runCmd(cmd) {
			feed(next)
		}
	}
	feed(tea.KeyPressMsg{Code: 'i', Text: "i"})
	for _, r := range "zzz" {
		feed(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	for _, size := range []tea.WindowSizeMsg{{Width: 40, Height: 12}, {Width: 120, Height: 30}} {
		feed(size)
		v := ansi.Strip(m.View().Content)
		if !strings.Contains(v, "zzz") {
			t.Errorf("%dx%d: typed answer not visible:\n%s", size.Width, size.Height, v)
		}
		if whole := strings.Contains(v, "really?"); whole != (size.Height == 30) {
			t.Errorf("%dx%d: whole question shown = %v:\n%s", size.Width, size.Height, whole, v)
		}
	}
}

// openAnswer opens the answer popup for alpha/active asking q, in a w x h window.
func openAnswer(t *testing.T, q string, w, h int) (string, *Model, func(tea.Msg)) {
	t.Helper()
	root, cfg := setup(t)
	path := filepath.Join(root, "alpha", "active.md")
	if err := plan.AppendLog(path, time.Now(), "ASK: "+q); err != nil {
		t.Fatal(err)
	}
	m := loaded(t, cfg, "alpha/active.md")
	p := &m
	var feed func(msg tea.Msg)
	feed = func(msg tea.Msg) {
		tm, cmd := p.Update(msg)
		*p = tm.(Model)
		for _, next := range runCmd(cmd) {
			feed(next)
		}
	}
	feed(tea.WindowSizeMsg{Width: w, Height: h})
	feed(tea.KeyPressMsg{Code: 'i', Text: "i"})
	return path, p, feed
}

// TestAnswerInputVisible: whatever the question and window, the line being typed shows.
func TestAnswerInputVisible(t *testing.T) {
	url := "The review on https://github.com/hionay/underway/pull/17#discussion_r123456789 wants internal/ui/popup.go split in two. Should I do that here or in a follow-up PR after this one merges?"
	for _, size := range []tea.WindowSizeMsg{{Width: 34, Height: 20}, {Width: 47, Height: 14}, {Width: 58, Height: 13}, {Width: 60, Height: 12}, {Width: 40, Height: 8}} {
		t.Run(fmt.Sprintf("%dx%d", size.Width, size.Height), func(t *testing.T) {
			_, m, feed := openAnswer(t, url, size.Width, size.Height)
			// four short lines fill the input, so the cursor is on its last row
			for _, l := range []string{"a", "b", "c"} {
				feed(tea.KeyPressMsg{Code: rune(l[0]), Text: l})
				feed(tea.KeyPressMsg{Code: 'j', Mod: tea.ModCtrl})
			}
			for _, r := range "zzz" {
				feed(tea.KeyPressMsg{Code: r, Text: string(r)})
			}
			if v := ansi.Strip(m.View().Content); !strings.Contains(v, "zzz") {
				t.Errorf("typed line not visible:\n%s", v)
			}
		})
	}
}

// TestAnswerStaleAsk: a question that changed under the open popup gets no answer.
func TestAnswerStaleAsk(t *testing.T) {
	path, m, feed := openAnswer(t, "x or y?", 120, 30)
	if err := plan.AppendLog(path, time.Now(), "ASK: something else?"); err != nil {
		t.Fatal(err)
	}
	feed(tea.KeyPressMsg{Code: 'y', Text: "y"})
	feed(tea.KeyPressMsg{Code: tea.KeyEnter})
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "ANSWER:") {
		t.Errorf("answered a changed question:\n%s", b)
	}
	if want := "active asks something else now, answer not sent"; !strings.Contains(m.footer, want) {
		t.Errorf("footer %q", m.footer)
	}
}
