package ui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/hionay/underway/internal/launch"
	"github.com/hionay/underway/internal/plan"
)

// send presses keys, feeding every message they cause back in, reloads included.
func send(m Model, keys ...string) Model {
	var feed func(msg tea.Msg)
	feed = func(msg tea.Msg) {
		tm, cmd := m.Update(msg)
		m = tm.(Model)
		for _, next := range runCmd(cmd) {
			feed(next)
		}
	}
	for _, k := range keys {
		feed(tea.KeyPressMsg{Text: k, Code: []rune(k)[0]})
	}
	return m
}

func wantStatus(t *testing.T, path, want string) {
	t.Helper()
	p, err := plan.Load(filepath.Dir(filepath.Dir(path)), path)
	if err != nil {
		t.Fatal(err)
	}
	if p.Status != want {
		t.Errorf("status %q, want %q", p.Status, want)
	}
}

// TestUndo: z puts a plan back to the exact status it had, once, also when the change emptied the list.
func TestUndo(t *testing.T) {
	root, cfg := setup(t)
	path := filepath.Join(root, "alpha", "active.md")
	for _, f := range []string{"alpha/broken.md", "alpha/nofront.md", "beta"} {
		if err := os.RemoveAll(filepath.Join(root, f)); err != nil {
			t.Fatal(err)
		}
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	m := send(loaded(t, cfg, "alpha/active.md"), "d", "y")
	wantStatus(t, path, "done")
	if m.footer != "alpha/active.md set to done · z undo" {
		t.Errorf("footer %q", m.footer)
	}
	if n := len(m.list.Items()); n != 0 {
		t.Fatalf("%d rows, want an empty list", n)
	}
	m = send(m, "p") // clears the footer, not the undo
	if m = send(m, "z"); m.footer != "alpha/active.md set back to active" {
		t.Errorf("footer %q", m.footer)
	}
	if b, _ := os.ReadFile(path); string(b) != string(before) {
		t.Errorf("after z:\n%s\nwant:\n%s", b, before)
	}
	if len(m.list.Items()) != 1 {
		t.Error("the plan is not listed again")
	}

	if err := plan.SetStatus(path, "done"); err != nil {
		t.Fatal(err)
	}
	if m = send(m, "z"); m.footer != "nothing to undo" {
		t.Errorf("second z: footer %q", m.footer)
	}
	wantStatus(t, path, "done")
}

// TestUndoDetail: z works in the detail view, on the last plan changed, and only one step back.
func TestUndoDetail(t *testing.T) {
	root, cfg := setup(t)
	path := filepath.Join(root, "alpha", "active.md")
	m := send(loaded(t, cfg, "alpha/active.md"), "r", "y", "enter")
	if m.detail == nil {
		t.Fatal("no detail view")
	}
	m = send(m, "x", "y", "z")
	wantStatus(t, path, "ready")
	if m.detail == nil || m.cur.Status != "ready" {
		t.Errorf("detail open %v, shows %q", m.detail != nil, m.cur.Status)
	}
	send(m, "z")
	wantStatus(t, path, "ready")
}

// TestUndoPrevious: the status restored is the file's at the write, not the one on screen.
func TestUndoPrevious(t *testing.T) {
	root, cfg := setup(t)
	path := filepath.Join(root, "alpha", "active.md")
	m := send(loaded(t, cfg, "alpha/active.md"), "d")
	if err := plan.SetStatus(path, "ready"); err != nil {
		t.Fatal(err)
	}
	send(m, "y", "z")
	wantStatus(t, path, "ready")
}

// TestUndoRefuses: a status changed by someone else since is left alone.
func TestUndoRefuses(t *testing.T) {
	root, cfg := setup(t)
	path := filepath.Join(root, "alpha", "active.md")
	m := send(loaded(t, cfg, "alpha/active.md"), "d", "y")
	if err := plan.SetStatus(path, "draft"); err != nil {
		t.Fatal(err)
	}
	if m = send(m, "z"); !strings.Contains(m.footer, "alpha/active.md is draft now, not done") {
		t.Errorf("footer %q", m.footer)
	}
	wantStatus(t, path, "draft")
}

// TestNoUndo: a change that failed, or that replaced invalid front matter, offers no undo and
// drops the one before it.
func TestNoUndo(t *testing.T) {
	for _, c := range []struct {
		name  string
		spoil func(path string) error
		want  string // footer after y
	}{
		{"failed write", os.Remove, "error: "},
		{"was invalid", func(path string) error { return os.WriteFile(path, []byte("---\nstatus: \"\"\n---\n# x\n"), 0o644) }, "alpha/active.md set to done"},
	} {
		t.Run(c.name, func(t *testing.T) {
			root, cfg := setup(t)
			m := send(loaded(t, cfg, "alpha/active.md"), "r", "y", "d")
			if m.undo == nil || m.confirm != "done" {
				t.Fatalf("setup: undo %v, confirm %q", m.undo, m.confirm)
			}
			if err := c.spoil(filepath.Join(root, "alpha", "active.md")); err != nil {
				t.Fatal(err)
			}
			m = send(m, "y")
			if m.undo != nil || !strings.HasPrefix(m.footer, c.want) || strings.Contains(m.footer, "z undo") {
				t.Errorf("undo %v, footer %q", m.undo, m.footer)
			}
		})
	}
}

// TestFinishClearsUndo: once finish runs a step on a plan, z must not reopen it without its
// worktree. Another plan's undo stays.
func TestFinishClearsUndo(t *testing.T) {
	_, cfg := setup(t)
	m := send(loaded(t, cfg, "alpha/active.md"), "d", "y")
	finish := func(rel string) Model {
		m := m
		m.closing = &closing{p: plan.Plan{Rel: rel}, steps: []launch.Step{{Cmd: "a", Run: func(context.Context) error { return nil }}}}
		return send(m, "y")
	}
	if got := finish("alpha/active.md"); got.closing != nil || got.undo != nil {
		t.Errorf("closing %v, undo %v", got.closing, got.undo)
	}
	if finish("beta/other.md").undo == nil {
		t.Error("finishing another plan dropped the undo")
	}
}
