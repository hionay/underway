package ui

import (
	"bytes"
	"errors"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/hionay/underway/internal/config"
	"github.com/hionay/underway/internal/ghpr"
	"github.com/hionay/underway/internal/plan"
	"github.com/hionay/underway/internal/run"
	"github.com/hionay/underway/internal/tag"
)

const openPR = `{"state":"OPEN","statusCheckRollup":[],"reviewDecision":""}`

// setup copies the fixtures to a temp root and returns a config for it.
func setup(t *testing.T) (string, *config.Config) {
	t.Helper()
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS("../../testdata/plans")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PLANS_DIR", root)
	t.Setenv("REX_BLOCK", "")
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(cfgPath, []byte("[projects]\nalpha = \""+t.TempDir()+"\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	return root, cfg
}

// TestFilterKeepsOrder: a PR state that would re-sort the list arrives while a filter is
// being typed; the order must not change under the cursor.
func TestFilterKeepsOrder(t *testing.T) {
	_, cfg := setup(t)
	r := &run.Fake{Fn: func(name string, args []string) ([]byte, error) {
		if name == "gh" && args[2] == "1" {
			time.Sleep(500 * time.Millisecond)
			return []byte(`{"state":"OPEN","statusCheckRollup":[{"__typename":"CheckRun","status":"COMPLETED","conclusion":"FAILURE"}]}`), nil
		}
		if name == "gh" {
			return []byte(openPR), nil
		}
		return nil, nil
	}}
	tm := teatest.NewTestModel(t, New(cfg, r), teatest.WithInitialTermSize(120, 30))
	wait := func(s string) {
		t.Helper()
		teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte(s)) },
			teatest.WithDuration(3*time.Second))
	}
	wait("alpha/active")
	tm.Type("/alpha")
	wait("ci failed")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	tm.Type("q")
	m := tm.FinalModel(t, teatest.WithFinalTimeout(3*time.Second)).(Model)

	var got, want []string
	for _, it := range m.list.Items() {
		got = append(got, it.(item).p.Rel)
	}
	for _, p := range rank(m.plans, tag.Inputs{States: map[string]ghpr.PR{}, Status: m.status, Ended: m.ended}, false) { // the order before any PR state arrived
		want = append(want, p.Rel)
	}
	if !slices.Equal(got, want) {
		t.Errorf("order changed under the filter:\n got %v\nwant %v", got, want)
	}
	if moved := rank(m.plans, m.inputs(), false); len(moved) < 2 || moved[1].Rel != "alpha/active.md" {
		t.Errorf("control: with ci failed, alpha/active.md should rank second, got %v", moved[1].Rel)
	}
}

// TestResortKeepsCursor: an unfiltered re-sort moves the rows but the cursor stays on the same plan.
func TestResortKeepsCursor(t *testing.T) {
	_, cfg := setup(t)
	var tm tea.Model = New(cfg, &run.Fake{Fn: func(string, []string) ([]byte, error) { return nil, nil }})
	tm, _ = tm.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	m := tm.(Model)
	ps, err := plan.List(m.root, "*", false)
	if err != nil {
		t.Fatal(err)
	}
	tm, _ = m.Update(plansMsg{plans: ps})
	m = tm.(Model)
	m.list.Select(2) // alpha/active.md: invalid plan, then the active section, oldest last
	if m.list.SelectedItem().(item).p.Rel != "alpha/active.md" {
		t.Fatalf("setup: selected %v", m.list.SelectedItem().(item).p.Rel)
	}
	tm, _ = m.Update(stateMsg{key: ghpr.Key("o/r", "1"), pr: ghpr.PR{State: "OPEN", Checks: "fail"}})
	m = tm.(Model)
	if i := m.list.Index(); i != 1 || m.list.SelectedItem().(item).p.Rel != "alpha/active.md" {
		t.Errorf("index %d, selected %v", i, m.list.SelectedItem().(item).p.Rel)
	}
}

// TestLiveReload: an edit to a plan shows up in the open detail view without R and costs
// no gh calls; deleting the file keeps the old copy on screen.
func TestLiveReload(t *testing.T) {
	root, cfg := setup(t)
	r := &run.Fake{Fn: func(name string, args []string) ([]byte, error) {
		if name == "gh" {
			return []byte(openPR), nil
		}
		return nil, nil
	}}
	tm := teatest.NewTestModel(t, New(cfg, r), teatest.WithInitialTermSize(120, 30))
	wait := func(s string, d time.Duration) {
		t.Helper()
		teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte(s)) },
			teatest.WithDuration(d))
	}
	wait("●", 3*time.Second)
	calls := len(r.Calls())
	tm.Send(tea.KeyPressMsg{Code: tea.KeyDown}) // alpha/active.md is third: invalid plan, then active, oldest last
	tm.Send(tea.KeyPressMsg{Code: tea.KeyDown})
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	wait("active · alpha/active · o/r", 3*time.Second) // the detail facts line; list rows never print this
	f := filepath.Join(root, "alpha", "active.md")
	w, err := os.OpenFile(f, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString("- 2026-01-03 c\n"); err != nil {
		t.Fatal(err)
	}
	w.Close()
	wait("2026-01-03", 8*time.Second) // the new entry's day heading
	if got := len(r.Calls()); got != calls {
		t.Errorf("reload made %d gh calls", got-calls)
	}
	if err := os.Remove(f); err != nil {
		t.Fatal(err)
	}
	time.Sleep(4 * time.Second) // one reload tick and then some
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEscape})
	tm.Type("q")
	m := tm.FinalModel(t, teatest.WithFinalTimeout(3*time.Second)).(Model)
	if slices.ContainsFunc(m.plans, func(p plan.Plan) bool { return p.Rel == "alpha/active.md" }) {
		t.Fatal("no reload after the delete; the test proved nothing")
	}
	if m.cur.Title != "Alpha one" || !strings.Contains(m.cur.Body, "2026-01-03 c") {
		t.Errorf("detail lost its copy: %q", m.cur.Title)
	}
}

// TestReloadUnderFilter: a reload that would re-rank the plans keeps the filtered order
// and never blanks the filtered rows.
func TestReloadUnderFilter(t *testing.T) {
	_, cfg := setup(t)
	var tm tea.Model = New(cfg, &run.Fake{Fn: func(string, []string) ([]byte, error) { return nil, nil }})
	tm, _ = tm.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	m := tm.(Model)
	ps, err := plan.List(m.root, "*", false)
	if err != nil {
		t.Fatal(err)
	}
	tm, _ = m.Update(plansMsg{plans: ps})
	m = tm.(Model)
	m.list.SetFilterText("alpha")
	before := rels(m.list.Items())
	visible := len(m.list.VisibleItems())
	if m.list.FilterState() == list.Unfiltered || visible == 0 {
		t.Fatalf("setup: filter %v, %d visible", m.list.FilterState(), visible)
	}
	ps2 := slices.Clone(ps)
	for i := range ps2 { // what an agent's write does to a plan without a dated Log line
		if ps2[i].Rel == "alpha/active.md" {
			ps2[i].Created = time.Now().Add(time.Hour)
			ps2[i].Title = "Alpha renamed"
		}
	}
	tm, _ = m.Update(plansMsg{plans: ps2})
	m = tm.(Model)
	if got := rels(m.list.Items()); !slices.Equal(got, before) {
		t.Errorf("order changed under the filter:\n got %v\nwant %v", got, before)
	}
	if n := len(m.list.VisibleItems()); n != visible {
		t.Errorf("%d rows visible after reload, want %d", n, visible)
	}
	if !slices.ContainsFunc(m.list.Items(), func(i list.Item) bool { return i.(item).p.Title == "Alpha renamed" }) {
		t.Error("row contents not updated")
	}
}

func rels(items []list.Item) []string {
	var out []string
	for _, it := range items {
		out = append(out, it.(item).p.Rel)
	}
	return out
}

// TestListFlow drives the list: rows load with PR states, close is refused for open PRs,
// and x then y drops the selected plan on disk.
func TestListFlow(t *testing.T) {
	root, cfg := setup(t)
	r := &run.Fake{Fn: func(name string, args []string) ([]byte, error) {
		if name == "gh" {
			return []byte(openPR), nil
		}
		return nil, nil
	}}

	tm := teatest.NewTestModel(t, New(cfg, r), teatest.WithInitialTermSize(120, 30))
	wait := func(s string) {
		t.Helper()
		teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte(s)) },
			teatest.WithDuration(3*time.Second))
	}
	wait("●")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyDown}) // alpha/active.md is third: invalid plan, then active, oldest last
	tm.Send(tea.KeyPressMsg{Code: tea.KeyDown})
	tm.Type("c")
	wait("finish needs every PR merged or closed")
	tm.Type("x") // no wait for the popup's text: the terminal diff may split it
	tm.Type("y")
	wait("set to dropped")
	tm.Type("q")
	tm.WaitFinished(t, teatest.WithFinalTimeout(3*time.Second))

	p, err := plan.Load(root, filepath.Join(root, "alpha", "active.md"))
	if err != nil || p.Status != "dropped" {
		t.Errorf("status %q, %v", p.Status, err)
	}
	for _, c := range r.Calls() {
		if !strings.HasPrefix(c, "gh ") {
			t.Errorf("unexpected call %q", c)
		}
	}
}

// TestSlugErr: a slug already taken in the project is rejected in the form, so typed input is kept.
func TestSlugErr(t *testing.T) {
	root, _ := setup(t)
	for _, c := range []struct {
		project, slug string
		ok            bool
	}{
		{"alpha", "active", false},
		{" alpha ", "active", false},
		{"alpha", "fresh", true},
		{"beta", "active", true},
		{"alpha", "Bad_Slug", false},
	} {
		if err := slugErr(root, c.project, c.slug); (err == nil) != c.ok {
			t.Errorf("slugErr(%q, %q) = %v", c.project, c.slug, err)
		}
	}
}

// TestFooterWraps: a footer wider than the window wraps in full, the view keeps the window's
// height, and the selected row stays on screen.
func TestFooterWraps(t *testing.T) {
	_, cfg := setup(t)
	tm, _ := New(cfg, &run.Fake{}).Update(tea.WindowSizeMsg{Width: 30, Height: 20})
	m := tm.(Model)
	var items []list.Item
	for _, s := range []string{"p1", "p2", "p3", "p4", "p5", "p6"} {
		items = append(items, item{p: plan.Plan{Slug: s, Rel: "x/" + s, Project: "x"}})
	}
	m.list.SetItems(items)
	m.list.Select(3)                                                             // the bottom row of the first page at this height
	m.footer = "error: " + strings.Repeat("/a/very/long/path", 9) + ".md exists" // wraps to 6 lines
	lines := strings.Split(m.View().Content, "\n")
	if len(lines) > 20 {
		t.Errorf("view is %d lines, window is 20", len(lines))
	}
	for _, l := range lines {
		if w := lipgloss.Width(l); w > 30 {
			t.Errorf("line is %d wide, window is 30: %q", w, l)
		}
	}
	got := strings.ReplaceAll(strings.Join(lines, ""), " ", "")
	if !strings.Contains(got, strings.ReplaceAll(m.footer, " ", "")) {
		t.Errorf("footer cut off:\n%s", strings.Join(lines, "\n"))
	}
	if !strings.Contains(m.View().Content, "x/p4") {
		t.Errorf("selected row hidden:\n%s", strings.Join(lines, "\n"))
	}
}

// TestQuitWarnsDuringHandover: q with a handover waiting warns first; a second q quits and
// any other key only closes the box.
func TestQuitWarnsDuringHandover(t *testing.T) {
	_, cfg := setup(t)
	m := New(cfg, &run.Fake{})
	m.handing["alpha/active"] = true
	q := tea.KeyPressMsg{Code: 'q', Text: "q"}
	next, cmd := m.Update(q)
	m = next.(Model)
	if v := ansi.Strip(m.View().Content); cmd != nil || !strings.Contains(v, "Quit?") {
		t.Fatalf("first q: cmd %v, view:\n%s", cmd != nil, v)
	}
	if other, cmd := press(m, "n"); cmd != nil || other.form != nil || other.quitArmed {
		t.Errorf("n: cmd %v, form %v, armed %v", cmd != nil, other.form != nil, other.quitArmed)
	}
	_, cmd = m.Update(q)
	if cmd == nil {
		t.Fatal("second q: no quit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Error("second q did not quit")
	}
}

// TestDetailKeys: plan keys act on the open plan, the confirm shows in the detail view,
// u/d no longer scroll, and a form opened there draws over it.
func TestDetailKeys(t *testing.T) {
	root, cfg := setup(t)
	path := filepath.Join(root, "alpha", "active.md")
	m := loaded(t, cfg, "alpha/active.md")

	m, _ = press(m, "enter")
	tm, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 8}) // shorter than the plan, so it scrolls
	m = tm.(Model)
	m, _ = press(m, "d")
	if v := ansi.Strip(m.View().Content); m.detail == nil || m.confirm != "done" || !strings.Contains(v, "Set done?") {
		t.Fatalf("d in detail: open %v, confirm %q, view:\n%s", m.detail != nil, m.confirm, v)
	}
	m, cmd := press(m, "y")
	if msg, ok := cmd().(statusMsg); !ok || msg.done.err != nil {
		t.Errorf("y: %#v", msg)
	}
	if p, _ := plan.Load(root, path); p.Status != "done" || m.detail == nil {
		t.Errorf("after y: status %q, detail open %v", p.Status, m.detail != nil)
	}
	ps, _ := plan.List(root, "*", false) // the reload leaves the done plan out
	tm, _ = m.Update(plansMsg{gen: m.gen, plans: ps})
	m = tm.(Model)
	if m.cur.Status != "done" {
		t.Errorf("detail view kept status %q after the reload", m.cur.Status)
	}

	if _, cmd := press(m, "e"); cmd == nil || m.detail == nil {
		t.Error("e in detail: no editor cmd")
	}

	y := m.detail.YOffset()
	m, _ = press(m, "u")
	if v := ansi.Strip(m.View().Content); m.confirm != "draft" || !strings.Contains(v, "done → draft") || m.detail.YOffset() != y {
		t.Errorf("u in detail: confirm %q, offset %d -> %d, view:\n%s", m.confirm, y, m.detail.YOffset(), v)
	}
	m, _ = press(m, "n")
	m, _ = press(m, "ctrl+d")
	if m.detail.YOffset() <= y {
		t.Errorf("ctrl+d did not scroll: offset %d", m.detail.YOffset())
	}

	m = loaded(t, cfg, "beta/nullstatus.md") // beta has no checkout: g asks for one
	m, _ = press(m, "enter")
	m, _ = press(m, "g")
	if !strings.Contains(m.View().Content, "Checkout for") {
		t.Errorf("form hidden behind the detail view:\n%s", m.View().Content)
	}
}

// loaded returns a sized model with the fixtures loaded and row rel selected.
func loaded(t *testing.T, cfg *config.Config, rel string) Model {
	t.Helper()
	var tm tea.Model = New(cfg, &run.Fake{Fn: func(string, []string) ([]byte, error) { return nil, nil }})
	tm, _ = tm.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	m := tm.(Model)
	ps, err := plan.List(m.root, "*", false)
	if err != nil {
		t.Fatal(err)
	}
	tm, _ = m.Update(plansMsg{gen: m.gen, plans: ps})
	m = tm.(Model)
	for i, it := range m.list.Items() {
		if it.(item).p.Rel == rel {
			m.list.Select(i)
			return m
		}
	}
	t.Fatalf("no row %s", rel)
	return m
}

func press(m Model, k string) (Model, tea.Cmd) {
	msg := tea.KeyPressMsg{Text: k, Code: []rune(k)[0]}
	switch k {
	case "tab":
		msg = tea.KeyPressMsg{Code: tea.KeyTab}
	case "enter":
		msg = tea.KeyPressMsg{Code: tea.KeyEnter}
	case "ctrl+d":
		msg = tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl}
	}
	tm, cmd := m.Update(msg)
	return tm.(Model), cmd
}

// TestDetailMarkdown: the detail view renders the plan body with Glamour, keeps the header,
// fits a narrow terminal and re-renders when the terminal reports a light background.
func TestDetailMarkdown(t *testing.T) {
	root, cfg := setup(t)
	const quote = "zebra yak walrus vole urchin tapir shrew raven quail puffin otter newt"
	body := "---\nstatus: active\nrepo: o/r\nprs: [1, 2]\nblocked_by: [other]\n---\n# Alpha one\n\n" +
		"## Why\n\nSome **bold** words. Use `code` here.\n\n> " + quote + "\n\n## Decisions\n\n```sh\necho hi\ngh pr create --title \"a long one\" --body-file /some/long/path/to/body.md\n```\n\n## Log\n- 2026-01-01 a\n"
	if err := os.WriteFile(filepath.Join(root, "alpha", "active.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	m := loaded(t, cfg, "alpha/active.md")
	m, _ = press(m, "enter")
	if c := m.detail.GetContent(); !strings.Contains(c, "**bold**") {
		t.Errorf("background unknown: want the plain text, got:\n%s", c)
	}
	tm, _ := m.Update(tea.BackgroundColorMsg{Color: color.Black})
	m = tm.(Model)
	c := ansi.Strip(m.detail.GetContent())
	for _, bad := range []string{"**", "```"} {
		if strings.Contains(c, bad) {
			t.Errorf("raw markdown %q left in:\n%s", bad, c)
		}
	}
	for _, want := range []string{"bold", "echo hi", "Alpha one", "alpha/active · o/r", "blocked by other", "PRs #1 …  #2 …", "Log", " · 2026-01-01"} {
		if !strings.Contains(c, want) {
			t.Errorf("missing %q in:\n%s", want, c)
		}
	}
	for _, bad := range []string{"## ", "alpha/active.md", ":OPEN", "\u00a0code", "code\u00a0"} {
		if strings.Contains(c, bad) {
			t.Errorf("unwanted %q in:\n%s", bad, c)
		}
	}

	tm, _ = m.Update(tea.WindowSizeMsg{Width: 30, Height: 20})
	m = tm.(Model)
	for line := range strings.SplitSeq(m.detail.GetContent(), "\n") {
		if w := ansi.StringWidth(line); w > 30 {
			t.Errorf("line %d wide: %q", w, ansi.Strip(line))
		}
		// every wrapped line of a quote keeps its bar
		if l := ansi.Strip(line); slices.ContainsFunc(strings.Fields(quote), func(w string) bool { return strings.Contains(l, w) }) && !strings.HasPrefix(l, "▏") {
			t.Errorf("quote line without its bar: %q", l)
		}
	}

	before := m.detail.GetContent()
	tm, _ = m.Update(tea.BackgroundColorMsg{Color: color.White})
	m = tm.(Model)
	if !m.light || m.detail.GetContent() == before {
		t.Errorf("light background: light=%v, content unchanged=%v", m.light, m.detail.GetContent() == before)
	}
	c = ansi.Strip(m.detail.GetContent())
	for _, bad := range []string{"## ", "\u00a0code", "code\u00a0"} {
		if strings.Contains(c, bad) {
			t.Errorf("light: unwanted %q in:\n%s", bad, c)
		}
	}
}

func TestDetailFrame(t *testing.T) {
	_, cfg := setup(t)
	m := loaded(t, cfg, "alpha/active.md")
	tm, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m, _ = press(tm.(Model), "enter")
	lines := strings.Split(ansi.Strip(m.View().Content), "\n")
	if !strings.Contains(lines[0], "underway › alpha/active") {
		t.Errorf("header %q", lines[0])
	}
	for i, l := range lines {
		if !strings.HasPrefix(l, "  ") {
			t.Errorf("line %d has no margin: %q", i, l)
		}
	}
	if last := lines[len(lines)-1]; !strings.Contains(last, "esc back · ? help") {
		t.Errorf("footer %q", last)
	}
	tm, _ = m.Update(tea.WindowSizeMsg{Width: 40, Height: 24})
	for l := range strings.SplitSeq(tm.(Model).View().Content, "\n") {
		if w := lipgloss.Width(l); w > 40 {
			t.Errorf("line is %d wide: %q", w, ansi.Strip(l))
		}
	}
}

// TestPreviewMore: a preview taller than its box ends on "↓ n more lines"; one that fits does not.
func TestPreviewMore(t *testing.T) {
	_, cfg := setup(t)
	m := loaded(t, cfg, "alpha/active.md")
	tm, _ := m.Update(tea.WindowSizeMsg{Width: 160, Height: 10})
	v := ansi.Strip(tm.View().Content)
	if !strings.Contains(v, "↓ ") || !strings.Contains(v, " more lines") {
		t.Errorf("short terminal, no more line:\n%s", v)
	}
	tm, _ = tm.Update(tea.WindowSizeMsg{Width: 160, Height: 60})
	if v := ansi.Strip(tm.View().Content); strings.Contains(v, "more lines") {
		t.Errorf("tall terminal says more:\n%s", v)
	}
}

// TestArgsSubmitAgent: submitting the g form under another agent makes the worktree first; its failure is shown, not started.
func TestArgsSubmitAgent(t *testing.T) {
	root, cfg := setup(t)
	t.Setenv("REX_BLOCK", "block:me")
	if err := os.WriteFile(filepath.Join(root, "alpha", "go.md"), []byte("---\nstatus: ready\nrepo: o/r\n---\n# Go\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	agy := config.Agent{Name: "agy", Cmd: []string{"agy", "-i"}}
	m := loaded(t, cfg, "alpha/go.md")
	p := m.list.SelectedItem().(item).p
	var failWT bool
	blocks := `{"blocks":[]}`
	r := &run.Fake{Fn: func(name string, args []string) ([]byte, error) {
		switch {
		case name == "rex":
			return []byte(blocks), nil
		case slices.Contains(args, "get-url"):
			return []byte("git@github.com:o/r.git\n"), nil
		case failWT && slices.Contains(args, "worktree"):
			return nil, errors.New("worktree boom")
		}
		return nil, nil
	}}
	m.r = r
	co := t.TempDir()
	for _, fail := range []bool{true, false} {
		failWT = fail
		m.askArgs(argsMsg{p: p, checkout: co, ag: agy})
		msg := m.submit(&m)()
		if fail {
			if im, ok := msg.(infoMsg); !ok || im.err == nil || im.err.Error() != "worktree boom" {
				t.Errorf("failing worktree: %#v", msg)
			}
		} else if sm, ok := msg.(startMsg); !ok || !strings.HasSuffix(sm.t.Label, "@agy") {
			t.Errorf("start: %#v", msg)
		}
	}

	// Auto-run started the plan while the form was open.
	m.askArgs(argsMsg{p: p, checkout: co, ag: agy})
	blocks = `{"blocks":[{"block_id":"block:9","label":"alpha/go"}]}`
	n := len(r.Calls())
	if im, ok := m.submit(&m)().(infoMsg); !ok || im.err == nil || !strings.Contains(im.err.Error(), "already has a pane") {
		t.Errorf("a second agent was started: %#v", im)
	}
	for _, c := range r.Calls()[n:] {
		if strings.Contains(c, "worktree add") {
			t.Errorf("made a worktree for a refused run: %s", c)
		}
	}

	// Until the worktree or pane exists, only the skip keeps auto-run off a submitted plan.
	m.askArgs(argsMsg{p: p, checkout: co, ag: agy})
	blocks = `{"blocks":[]}`
	clear(m.autoSkip)
	start := m.submit(&m)
	if !m.autoSkip[p.Rel] {
		t.Error("auto-run may pick the submitted plan")
	}
	// The plan was dropped while the form was open.
	if err := plan.SetStatus(p.Path, "dropped"); err != nil {
		t.Fatal(err)
	}
	if im, ok := start().(infoMsg); !ok || im.err == nil {
		t.Errorf("started a dropped plan: %#v", im)
	}
}

func TestAgentSwitch(t *testing.T) {
	_, cfg := setup(t)
	cfg.Agents["agy"] = config.Agent{Name: "agy", Cmd: []string{"agy", "-i"}}
	m := loaded(t, cfg, "alpha/active.md")

	m, _ = press(m, "tab")
	if h := firstLine(m.View().Content); !strings.Contains(h, "· agy") {
		t.Fatalf("header %q", h)
	}
	m, cmd := press(m, "G")
	if want := "G runs claude only · tab switches back to claude"; m.footer != want || cmd != nil {
		t.Errorf("G: footer %q, cmd %v", m.footer, cmd != nil)
	}
	m2, _ := m.Update(argsMsg{p: m.plans[0], checkout: "/co", ag: cfg.Agents["agy"]})
	if v := m2.(Model).View().Content; !strings.Contains(v, "under agy") || !strings.Contains(v, "Extra agy args") {
		t.Errorf("args form under agy:\n%s", v)
	}
	m, cmd = press(m, "w")
	if cmd == nil {
		t.Fatal("w: no cmd")
	}
	if msg, ok := cmd().(infoMsg); !ok || msg.err == nil || msg.err.Error() != "write has no agy prompt · tab switches back to claude" {
		t.Errorf("w under agy: %#v", msg)
	}
	m, _ = press(m, "tab")
	if h := firstLine(m.View().Content); strings.Contains(h, "agy") {
		t.Errorf("header after tab back %q", h)
	}

	m, _ = press(m, "/")
	m, _ = press(m, "tab")
	if h := firstLine(m.View().Content); strings.Contains(h, "agy") || m.agent != config.Claude {
		t.Errorf("tab in filter switched the agent: %q", h)
	}

	_, cfg = setup(t)
	m = loaded(t, cfg, "alpha/active.md")
	m, _ = press(m, "tab")
	if h := firstLine(m.View().Content); m.footer != "only claude is set up: add [agents.<name>] to the config" || strings.Contains(h, "· claude") {
		t.Errorf("one agent: footer %q header %q", m.footer, h)
	}
}

func TestDebrief(t *testing.T) {
	root, cfg := setup(t)
	path := filepath.Join(root, "alpha", "active.md")
	m := loaded(t, cfg, "alpha/active.md")
	send := func(msg tea.Msg) {
		t.Helper()
		tm, _ := m.Update(msg)
		m = tm.(Model)
	}
	panes := func(labels ...string) {
		t.Helper()
		ps := map[string]string{}
		for _, l := range labels {
			ps[l] = "b-" + l
		}
		send(blocksMsg{gen: m.gen, panes: ps})
	}
	reload := func() {
		t.Helper()
		ps, err := plan.List(root, "*", false)
		if err != nil {
			t.Fatal(err)
		}
		send(plansMsg{gen: m.gen, plans: ps})
	}
	tag := func() string {
		t.Helper()
		for _, it := range m.list.Items() {
			if i := it.(item); i.p.Rel == "alpha/active.md" {
				return i.need()
			}
		}
		t.Fatal("no alpha/active row")
		return ""
	}

	panes("alpha/active")
	panes()
	if got := tag(); got != "no log line" {
		t.Fatalf("pane ended without a Log line: tag %q", got)
	}
	panes("alpha/active")
	if got := tag(); got != "" {
		t.Errorf("pane back: tag %q", got)
	}
	panes()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(b, "- 2026-12-09 done for today\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	reload()
	if got := tag(); got != "" {
		t.Errorf("Log line written: tag %q", got)
	}

	panes("alpha/active")
	reload()
	panes("alpha/active")
	if got := tag(); got != "" {
		t.Errorf("reload between two polls with the pane: tag %q", got)
	}
}

func TestDebriefActionPane(t *testing.T) {
	_, cfg := setup(t)
	m := loaded(t, cfg, "alpha/active.md")
	for _, ps := range []map[string]string{{"alpha/active:review": "b2"}, {}} {
		tm, _ := m.Update(blocksMsg{gen: m.gen, panes: ps})
		m = tm.(Model)
	}
	if len(m.ended) != 0 {
		t.Errorf("action pane closed: ended %v", m.ended)
	}
}

// A pane of another agent is still open while its plan is hidden: the Log line it was first seen with stays.
func TestDebriefHiddenPlanOtherAgent(t *testing.T) {
	_, cfg := setup(t)
	m := loaded(t, cfg, "alpha/active.md")
	for _, label := range []string{"alpha/active", "alpha/active@agy"} {
		ids := map[string]string{label: "b1"}
		clear(m.live)
		m.debrief(ids)
		plans := m.plans
		m.plans = nil // hidden: done or dropped
		m.debrief(ids)
		if _, ok := m.live["alpha/active"]; !ok {
			t.Errorf("%s: pane forgotten while its plan is hidden", label)
		}
		m.debrief(nil)
		if len(m.live) != 0 {
			t.Errorf("%s: closed pane kept: %v", label, m.live)
		}
		m.plans = plans
	}
}

// TestViewFitsSections: section box borders never push the view past the terminal height.
func TestViewFitsSections(t *testing.T) {
	_, cfg := setup(t)
	var tm tea.Model = New(cfg, &run.Fake{Fn: func(string, []string) ([]byte, error) { return nil, nil }})
	m := tm.(Model)
	ps, err := plan.List(m.root, "*", true)
	if err != nil {
		t.Fatal(err)
	}
	for h := 4; h <= 40; h++ {
		tm, _ = tm.Update(tea.WindowSizeMsg{Width: 60, Height: h})
		tm, _ = tm.Update(plansMsg{plans: ps})
		for range len(ps) {
			v := tm.View().Content
			if got := lipgloss.Height(v); got > h {
				t.Fatalf("height %d: view is %d lines:\n%s", h, got, ansi.Strip(v))
			}
			tm, _ = tm.Update(tea.KeyPressMsg{Code: tea.KeyDown})
		}
	}
}

func TestColorSchemeReport(t *testing.T) {
	_, cfg := setup(t)
	m := loaded(t, cfg, "alpha/active.md")
	tm, _ := m.Update(tea.BackgroundColorMsg{Color: color.White})
	m = tm.(Model)
	tm, _ = m.Update(uv.DarkColorSchemeEvent{})
	if m = tm.(Model); m.light || m.pal.bg != dragon.bg {
		t.Fatalf("dark report: light=%v", m.light)
	}
	tm, _ = m.Update(uv.LightColorSchemeEvent{})
	if m = tm.(Model); !m.light || m.pal.bg != lotus.bg {
		t.Fatalf("light report: light=%v", m.light)
	}
}

// TestNotify: only a change into an alert tag notifies, never the first computed tag or the
// first PR fetch after startup.
func TestNotify(t *testing.T) {
	_, cfg := setup(t)
	m := New(cfg, &run.Fake{Fn: func(string, []string) ([]byte, error) { return nil, nil }})
	m.plans = []plan.Plan{{Rel: "alpha/a.md", Project: "alpha", Slug: "a", Status: "active", Repo: "o/r", PRs: []string{"1"}}}
	m.status = map[string]string{"alpha/a": "active"}
	key := ghpr.Key("o/r", "1")
	alerted := func() bool {
		t.Helper()
		cmd := m.notify()
		if cmd == nil {
			return false
		}
		raw, ok := cmd().(tea.RawMsg)
		if !ok || !strings.Contains(raw.Msg.(string), "underway: alpha/a: ") {
			t.Fatalf("unexpected message %#v", cmd())
		}
		return true
	}
	m.states[key] = ghpr.PR{State: pending}
	if alerted() {
		t.Error("alert while the PR is unfetched")
	}
	m.states[key] = ghpr.PR{State: "OPEN", Checks: "fail"}
	if alerted() {
		t.Error("alert on the first fetch")
	}
	m.states[key] = ghpr.PR{State: "OPEN", Checks: "pass"}
	if alerted() {
		t.Error("alert on a clear")
	}
	m.states[key] = ghpr.PR{State: "OPEN", Checks: "fail"}
	if !alerted() {
		t.Error("no alert on a refetch that turns CI failed")
	}
	if alerted() {
		t.Error("alert repeated with no change")
	}
	m.states[key] = ghpr.PR{State: ghpr.Unknown}
	alerted()
	m.states[key] = ghpr.PR{State: "OPEN", Checks: "fail"}
	if alerted() {
		t.Error("alert repeated after a failed gh call")
	}
	m.states[key] = ghpr.PR{State: "OPEN", Checks: "pass"}
	alerted()
	m.plans[0].Body = "## Log\n- 2026-12-10 ASK: which one?\n"
	if !alerted() {
		t.Error("no alert on a new ASK line")
	}
}

// TestNotifyUnblocked: a ready plan that was blocked and gets the run tag notifies once.
func TestNotifyUnblocked(t *testing.T) {
	_, cfg := setup(t)
	m := New(cfg, &run.Fake{})
	p := plan.Plan{Rel: "alpha/a.md", Project: "alpha", Slug: "a", Status: "ready", BlockedBy: []string{"b"}}
	sent := func(status, blocker string) bool {
		t.Helper()
		p.Status = status
		m.plans, m.status = []plan.Plan{p}, map[string]string{"alpha/b": blocker}
		cmd := m.notify()
		if cmd == nil {
			return false
		}
		if raw, ok := cmd().(tea.RawMsg); !ok || !strings.Contains(raw.Msg.(string), "underway: alpha/a: unblocked, ready to run") {
			t.Fatalf("unexpected message %#v", cmd())
		}
		return true
	}
	if sent("ready", "done") {
		t.Error("sent on the first load")
	}
	for range 2 {
		if sent("ready", "dropped") {
			t.Error("sent with a dropped blocker")
		}
	}
	if !sent("ready", "done") {
		t.Error("nothing sent when the blocker is done")
	}
	if sent("ready", "done") {
		t.Error("sent twice")
	}
	if sent("draft", "active") || sent("ready", "done") {
		t.Error("sent on draft to ready")
	}
}

// typeFilter types text into the filter and feeds back the list's match results, which bubbles
// computes in a Cmd.
func typeFilter(m Model, text string) Model {
	m, _ = press(m, "/")
	for _, k := range text {
		var cmd tea.Cmd
		m, cmd = press(m, string(k))
		for _, msg := range runCmd(cmd) {
			if fm, ok := msg.(list.FilterMatchesMsg); ok {
				tm, _ := m.Update(fm)
				m = tm.(Model)
			}
		}
	}
	return m
}

// runCmd returns the messages cmd produces, expanding batches and dropping what takes over 50ms (blink ticks).
func runCmd(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	ch := make(chan tea.Msg, 1)
	go func() { ch <- cmd() }()
	select {
	case msg := <-ch:
		if b, ok := msg.(tea.BatchMsg); ok {
			var out []tea.Msg
			for _, c := range b {
				out = append(out, runCmd(c)...)
			}
			return out
		}
		return []tea.Msg{msg}
	case <-time.After(50 * time.Millisecond):
		return nil
	}
}

func firstLine(v string) string { return ansi.Strip(strings.SplitN(v, "\n", 2)[0]) }

func TestLoadErrorInFooter(t *testing.T) {
	_, cfg := setup(t)
	m := loaded(t, cfg, "alpha/active.md")
	tm, _ := m.Update(plansMsg{gen: m.gen, err: errors.New("boom")})
	m = tm.(Model)
	lines := strings.Split(m.View().Content, "\n")
	if m.footer != "error: boom" || !strings.Contains(lines[len(lines)-1], "error: boom") {
		t.Errorf("footer %q, last line %q", m.footer, lines[len(lines)-1])
	}
}

// TestScrollKeepsSelection: moving down a long list keeps the selected row on screen, under
// the box top that stays at the first line.
func TestScrollKeepsSelection(t *testing.T) {
	_, cfg := setup(t)
	var tm tea.Model = New(cfg, &run.Fake{})
	tm, _ = tm.Update(tea.WindowSizeMsg{Width: 60, Height: 12})
	m := tm.(Model)
	var items []list.Item
	for i := 1; i <= 20; i++ {
		items = append(items, item{p: plan.Plan{Title: fmt.Sprintf("t%02d", i), Slug: fmt.Sprintf("p%02d", i), Rel: fmt.Sprintf("x/p%02d.md", i), Project: "x", Status: "draft"}})
	}
	m.list.SetItems(items)
	tm = m
	for range 15 {
		tm, _ = tm.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	}
	v := tm.View().Content
	lines := strings.Split(ansi.Strip(v), "\n")
	if !strings.Contains(v, "x/p16") || !strings.HasPrefix(lines[1], "  ╭─ DRAFT 20") || len(lines) > 12 {
		t.Errorf("%d lines:\n%s", len(lines), ansi.Strip(v))
	}
}

// TestViewWidths: no screen is wider than the terminal, with a second agent, the retro note
// and a filter that matches nothing.
func TestViewWidths(t *testing.T) {
	_, cfg := setup(t)
	cfg.Agents["agy"] = config.Agent{Name: "agy", Cmd: []string{"agy", "-i"}}
	for _, w := range []int{40, 80, 160} {
		m := loaded(t, cfg, "alpha/active.md")
		tm, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: 24})
		m = tm.(Model)
		m.retro = true
		m, _ = press(m, "tab")
		check := func(name string, m Model) {
			t.Helper()
			for l := range strings.SplitSeq(m.View().Content, "\n") {
				if got := lipgloss.Width(l); got > w {
					t.Errorf("%s at %d: line is %d wide: %q", name, w, got, ansi.Strip(l))
				}
			}
		}
		check("list", m)
		d, _ := press(m, "enter")
		check("detail", d)
		h, _ := press(m, "?")
		check("help", h)
		f := typeFilter(m, "zzz")
		check("filter", f)
		if v := ansi.Strip(f.View().Content); !strings.Contains(firstLine(v), "0 of") && w > 40 || !strings.Contains(v, "no matches") {
			t.Errorf("filter at %d:\n%s", w, v)
		}
	}
}

func TestSplitPreview(t *testing.T) {
	_, cfg := setup(t)
	m := loaded(t, cfg, "alpha/active.md")
	tm, _ := m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	tm, _ = tm.Update(tea.BackgroundColorMsg{Color: color.Black})
	m = tm.(Model)
	lw := m.listWidth()
	if lw != 70 {
		t.Fatalf("listWidth %d, want 70", lw)
	}
	right := func(m Model) string {
		var out []string
		for l := range strings.SplitSeq(m.View().Content, "\n") {
			out = append(out, strings.TrimSpace(ansi.Strip(ansi.Cut(l, 2+lw+1, 160))))
		}
		return strings.Join(out, "\n")
	}
	sel := m.list.SelectedItem().(item).p
	r := right(m)
	if !strings.Contains(r, sel.Title) || !strings.Contains(r, sel.Project+"/"+sel.Slug) {
		t.Fatalf("preview misses %q:\n%s", sel.Title, r)
	}
	if rl := strings.Split(r, "\n"); !strings.HasPrefix(rl[1], "╭") || !strings.HasSuffix(rl[1], "╮") || !strings.HasPrefix(rl[2], "│") || !strings.HasPrefix(rl[len(rl)-2], "╰") {
		t.Errorf("preview not boxed below the header:\n%s", r)
	}
	m, _ = press(m, "down")
	next := m.list.SelectedItem().(item).p
	r = right(m)
	if next.Rel == sel.Rel || !strings.Contains(r, next.Title) || strings.Contains(r, sel.Project+"/"+sel.Slug+" ") {
		t.Errorf("preview did not follow the selection to %q:\n%s", next.Title, r)
	}

	m, _ = press(m, "p")
	if m.listWidth() != m.contentWidth() || strings.Contains(right(m), next.Title) {
		t.Errorf("p left the preview up: listWidth %d", m.listWidth())
	}
	m, _ = press(m, "p")
	if m.listWidth() != lw || !strings.Contains(right(m), next.Title) {
		t.Errorf("p again did not bring the preview back: listWidth %d", m.listWidth())
	}

	md := m.detailContent(plan.Plan{Title: "Echo plan", Body: "# Echo plan\n\nSome text."}, 80, "")
	if n := strings.Count(ansi.Strip(md), "Echo plan"); n != 1 {
		t.Errorf("preview shows the title %d times:\n%s", n, ansi.Strip(md))
	}

	tm, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = tm.(Model)
	if m.listWidth() != 116 {
		t.Fatalf("listWidth %d at 120, want 116", m.listWidth())
	}
	for l := range strings.SplitSeq(ansi.Strip(m.View().Content), "\n") {
		if strings.Contains(l, "│ ") && strings.Contains(ansi.Cut(l, 2+116+1, 2+116+2), "│") {
			t.Errorf("split divider below the threshold: %q", l)
		}
	}
}

func TestTidy(t *testing.T) {
	in := "See https://github.com/Globex/issues/issues/4180 and <https://github.com/o/r/pull/7>, " +
		"comment https://github.com/o/r/issues/1#issuecomment-99. Keep [the PR](https://github.com/o/r/pull/8). On 2026-12-08."
	want := "See Globex/issues#4180 and o/r#7, comment o/r#1 comment. Keep [the PR](https://github.com/o/r/pull/8). On 2026\u201112\u201108."
	if got := tidy(in); got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	for in, want := range map[string]string{
		"https://github.com/o/r/pull/12/files.":                       "o/r#12.",
		"see https://github.com/o/r/pull/12#discussion_r9":            "see o/r#12",
		"https://github.com/o/r/pull/12?x=1, then":                    "o/r#12, then",
		"[d](plans/2026-12-08-foo.md) and [e](2026-12-08.md)":         "[d](plans/2026-12-08-foo.md) and [e](2026-12-08.md)",
		"run `date -d 2026-12-08` or `https://github.com/o/r/pull/1`": "run `date -d 2026-12-08` or `https://github.com/o/r/pull/1`",
		"```sh\ndate -d 2026-12-08\n```\n2026-12-08":                  "```sh\ndate -d 2026-12-08\n```\n2026\u201112\u201108",
		"[1]: https://github.com/o/r/pull/3":                          "[1]: https://github.com/o/r/pull/3",
	} {
		if got := tidy(in); got != want {
			t.Errorf("tidy(%q)\n got  %q\n want %q", in, got, want)
		}
	}
}

// TestDateNotSplit: at every wrap width a date in the detail view stays on one line.
func TestDateNotSplit(t *testing.T) {
	_, cfg := setup(t)
	m := loaded(t, cfg, "alpha/active.md")
	p := plan.Plan{Title: "T", Body: "Handed back on 2026-12-08 by the owner."}
	for w := 20; w <= 40; w++ {
		if out := ansi.Strip(m.detailContent(p, w, "")); !strings.Contains(out, "2026\u201112\u201108") {
			t.Errorf("width %d split the date:\n%s", w, out)
		}
	}
}

func TestHelpOverlay(t *testing.T) {
	_, cfg := setup(t)
	m := loaded(t, cfg, "alpha/active.md")
	m, _ = press(m, "?")
	v := ansi.Strip(m.View().Content)
	if m.help == nil {
		t.Fatal("? did not open help")
	}
	for _, want := range []string{"Navigate", "Plan", "Agent", "page down", "finish + clean up", "hide/show preview", "retro"} {
		if !strings.Contains(v, want) {
			t.Errorf("missing %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "•") {
		t.Errorf("stock separator in:\n%s", v)
	}
	if line, _, _ := strings.Cut(v[strings.Index(v, "Navigate"):], "\n"); !strings.Contains(line, "Plan") {
		t.Errorf("groups not side by side: %q", line)
	}
	m, _ = press(m, "?")
	if m.help != nil {
		t.Error("second ? did not close help")
	}

	m, _ = press(m, "enter")
	m, _ = press(m, "?")
	if m.help == nil {
		t.Fatal("? in the detail view did not open help")
	}
	m, _ = press(m, "esc")
	if m.help != nil || m.detail == nil {
		t.Errorf("esc: help %v, detail open %v", m.help != nil, m.detail != nil)
	}
	m, _ = press(m, "esc")

	m, _ = press(m, "/")
	m, _ = press(m, "?")
	if m.help != nil || m.list.FilterValue() != "?" {
		t.Errorf("? while typing a filter: help %v, filter %q", m.help != nil, m.list.FilterValue())
	}

	m = loaded(t, cfg, "alpha/active.md")
	tm, _ := m.Update(tea.WindowSizeMsg{Width: 40, Height: 12})
	m, _ = press(tm.(Model), "?")
	lines := strings.Split(m.View().Content, "\n")
	if len(lines) > 12 {
		t.Errorf("%d lines at height 12", len(lines))
	}
	before := m.help.YOffset()
	m, _ = press(m, "j")
	if m.help.YOffset() == before {
		t.Errorf("j did not scroll: offset %d", before)
	}
}

// TestMouse: the wheel moves the selection, a click selects a row, a click on the selected row
// opens it, and clicks off the rows do nothing.
func TestMouse(t *testing.T) {
	_, cfg := setup(t)
	var tm tea.Model = New(cfg, &run.Fake{})
	tm, _ = tm.Update(tea.WindowSizeMsg{Width: 60, Height: 12})
	m := tm.(Model)
	var items []list.Item
	for i := 1; i <= 20; i++ {
		items = append(items, item{p: plan.Plan{Title: fmt.Sprintf("t%02d", i), Slug: fmt.Sprintf("p%02d", i), Rel: fmt.Sprintf("x/p%02d.md", i), Project: "x", Status: "draft"}})
	}
	m.list.SetItems(items)
	tm = m
	send := func(msg tea.Msg) Model {
		t.Helper()
		tm, _ = tm.Update(msg)
		return tm.(Model)
	}
	if m = send(tea.MouseWheelMsg{X: 10, Y: 5, Button: tea.MouseWheelDown}); m.list.Index() != 1 {
		t.Fatalf("wheel down: index %d", m.list.Index())
	}
	send(tea.MouseWheelMsg{X: 10, Y: 5, Button: tea.MouseWheelUp})
	// header y=0, box top y=1, row 0 at y=2-3, row 1's blank top y=4 and title y=5
	if m = send(tea.MouseClickMsg{X: 10, Y: 5, Button: tea.MouseLeft}); m.list.Index() != 1 || m.detail != nil {
		t.Fatalf("click: index %d, detail %v", m.list.Index(), m.detail != nil)
	}
	for _, off := range []tea.MouseClickMsg{{X: 0, Y: 2, Button: tea.MouseLeft}, {X: 10, Y: 0, Button: tea.MouseLeft}, {X: 10, Y: 11, Button: tea.MouseLeft}, {X: 10, Y: 2, Button: tea.MouseRight}} {
		if m = send(off); m.list.Index() != 1 || m.detail != nil {
			t.Errorf("%+v: index %d, detail %v", off, m.list.Index(), m.detail != nil)
		}
	}
	if m = send(tea.MouseClickMsg{X: 10, Y: 6, Button: tea.MouseLeft}); m.detail == nil || m.cur.Slug != "p02" {
		t.Fatalf("click on the selected row: detail %v, cur %q", m.detail != nil, m.cur.Slug)
	}
	if m = send(tea.MouseClickMsg{X: 10, Y: 2, Button: tea.MouseLeft}); m.list.Index() != 1 {
		t.Errorf("click under the detail view moved the list to %d", m.list.Index())
	}
	// scrolled: the first body line is the pinned box top, then row 15's title
	m = send(tea.KeyPressMsg{Code: tea.KeyEscape})
	for range 14 {
		m = send(tea.KeyPressMsg{Code: tea.KeyDown})
	}
	lines := strings.Split(ansi.Strip(m.View().Content), "\n")
	for y, l := range lines {
		if strings.Contains(l, "t14") {
			if m = send(tea.MouseClickMsg{X: 10, Y: y, Button: tea.MouseLeft}); m.list.Index() != 13 {
				t.Errorf("scrolled click on t14 at y=%d selected %d", y, m.list.Index())
			}
			return
		}
	}
	t.Errorf("t14 not on screen:\n%s", strings.Join(lines, "\n"))
}

// TestGroupByProject: o switches to project boxes and back, and the header says which.
func TestGroupByProject(t *testing.T) {
	_, cfg := setup(t)
	m := loaded(t, cfg, "alpha/active.md")
	m, _ = press(m, "o")
	v := ansi.Strip(m.View().Content)
	if !strings.Contains(v, "underway › by project") || !strings.Contains(v, "╭─ alpha ") || strings.Contains(v, "╭─ ACTIVE ") {
		t.Errorf("by project:\n%s", v)
	}
	if it, _ := m.list.SelectedItem().(item); it.p.Rel != "alpha/active.md" {
		t.Errorf("selection moved to %q", it.p.Rel)
	}
	m, _ = press(m, "o")
	if v := ansi.Strip(m.View().Content); strings.Contains(v, "by project") || !strings.Contains(v, "╭─ ACTIVE ") {
		t.Errorf("back by status:\n%s", v)
	}
}

// TestGroupByProjectFiltered: o under an applied filter, then esc, leaves the rows in project
// order at once, and a filtered row keeps its project in the path.
func TestGroupByProjectFiltered(t *testing.T) {
	_, cfg := setup(t)
	m := loaded(t, cfg, "alpha/active.md")
	m = typeFilter(m, "a")
	m, _ = press(m, "enter")
	m, _ = press(m, "o")
	if v := ansi.Strip(m.View().Content); !strings.Contains(v, "alpha/") && !strings.Contains(v, "beta/") {
		t.Errorf("filtered rows lost their project:\n%s", v)
	}
	m, _ = press(m, "esc")
	var got, want []string
	for _, it := range m.list.Items() {
		got = append(got, it.(item).p.Rel)
	}
	for _, p := range rank(m.plans, m.inputs(), true) {
		want = append(want, p.Rel)
	}
	if !slices.Equal(got, want) {
		t.Errorf("after esc: got %v, want %v", got, want)
	}
}

// TestAutoRun: a ready plan with no blockers and a saved checkout starts under claude in a pane;
// a failed start skips the plan for the session; the header shows the count while on.
func TestAutoRun(t *testing.T) {
	root, cfg := setup(t)
	t.Setenv("REX_BLOCK", "block:me")
	cfg.AutoRun = 1
	path := filepath.Join(root, "alpha", "go.md")
	if err := os.WriteFile(path, []byte("---\nstatus: ready\nrepo: o/r\n---\n# Go\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg.Projects["alpha"] = t.TempDir()
	r := &run.Fake{Fn: func(name string, args []string) ([]byte, error) {
		switch {
		case name == "rex" && args[0] == "block" && args[1] == "ls":
			return []byte(`{"blocks":[]}`), nil
		case name == "git" && slices.Contains(args, "get-url"):
			return []byte("git@github.com:o/r.git\n"), nil
		}
		return nil, nil
	}}
	m := New(cfg, r)
	cmd := m.autoRun()
	if cmd == nil {
		t.Fatal("autoRun returned nil")
	}
	if m.autoRun() != nil {
		t.Error("second autoRun while busy")
	}
	msg, ok := cmd().(autoMsg)
	if !ok || msg.p.Rel != "alpha/go.md" || msg.err != nil {
		t.Fatalf("auto msg %+v", msg)
	}
	var split string
	for _, c := range r.Calls() {
		if strings.HasPrefix(c, "rex split") {
			split = c
		}
	}
	for _, want := range []string{"--label alpha/go ", "/plan-implement " + path, "-w go"} {
		if !strings.Contains(split, want) {
			t.Errorf("split %q lacks %q", split, want)
		}
	}

	// A start is skipped for the session too: its pane may close before claude makes the worktree.
	tm, cmd := m.Update(msg)
	m = tm.(Model)
	if cmd == nil || !m.autoSkip["alpha/go.md"] || m.autoBusy || m.footer != "auto-started alpha/go" {
		t.Errorf("started: cmd %v skip %v busy %v footer %q", cmd != nil, m.autoSkip, m.autoBusy, m.footer)
	}
	if empty, _ := m.autoRun()().(autoMsg); empty.p.Rel != "" { // only alpha/go qualifies, and it is skipped
		t.Errorf("started plan picked again: %+v", empty)
	}
	tm, _ = m.Update(autoMsg{})
	if m = tm.(Model); m.autoBusy || m.footer != "auto-started alpha/go" {
		t.Errorf("nothing to start: busy %v footer %q", m.autoBusy, m.footer)
	}
	tm, _ = m.Update(autoMsg{err: errors.New("list")})
	if m = tm.(Model); m.footer != "error: list" {
		t.Errorf("list error footer %q", m.footer)
	}

	m = New(cfg, r)
	m.autoBusy = true
	tm, _ = m.Update(autoMsg{msg.p, errors.New("boom")})
	m = tm.(Model)
	if !m.autoSkip["alpha/go.md"] || m.autoBusy || !strings.Contains(m.footer, "auto-run skipped alpha/go: boom") {
		t.Errorf("failed: skip %v busy %v footer %q", m.autoSkip, m.autoBusy, m.footer)
	}

	m = New(cfg, r)
	if h := ansi.Strip(m.header(120, "")); !strings.Contains(h, "auto 0/1") {
		t.Errorf("header with no panes %q", h)
	}
	m.plans = []plan.Plan{msg.p}
	m.panes["alpha/go"], m.panes["alpha/go:review"] = "block:1", "block:2"
	if h := ansi.Strip(m.header(120, "")); !strings.Contains(h, "auto 1/1") {
		t.Errorf("header with a plan pane %q", h)
	}

	tm, _ = New(cfg, r).Update(stampMsg{})
	if !tm.(Model).autoBusy {
		t.Error("the reload tick did not start auto-run")
	}

	cfg.AutoRun = 0
	if m = New(cfg, r); m.autoRun() != nil {
		t.Error("autoRun with auto_run = 0")
	}
}

// TestAnswerKey: i refuses a plan that asks nothing or waits for a handover, else a submitted
// answer goes into the Log and the ASK is gone.
func TestAnswerKey(t *testing.T) {
	root, cfg := setup(t)
	m := loaded(t, cfg, "alpha/active.md")
	m, _ = press(m, "i")
	if m.form != nil || m.footer != "active asks nothing" {
		t.Errorf("no ask: footer %q", m.footer)
	}

	path := filepath.Join(root, "alpha", "active.md")
	if err := plan.AppendLog(path, time.Now(), "ASK: x or y?"); err != nil {
		t.Fatal(err)
	}
	m = loaded(t, cfg, "alpha/active.md")
	m.handing["alpha/active"] = true
	m, _ = press(m, "i")
	if m.form != nil || m.footer != "handover of active is waiting for its Log line, answer in the pane" {
		t.Errorf("handover: footer %q", m.footer)
	}
	delete(m.handing, "alpha/active")

	var done []doneMsg
	var feed func(msg tea.Msg)
	feed = func(msg tea.Msg) {
		if d, ok := msg.(doneMsg); ok {
			done = append(done, d)
			return
		}
		tm, cmd := m.Update(msg)
		m = tm.(Model)
		for _, next := range runCmd(cmd) {
			feed(next)
		}
	}
	feed(tea.KeyPressMsg{Code: 'i', Text: "i"})
	if v := ansi.Strip(m.View().Content); !strings.Contains(v, "Answer alpha/active") || !strings.Contains(v, "x or y?") {
		t.Fatalf("form:\n%s", v)
	}
	feed(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.form == nil {
		t.Fatal("an empty answer was taken")
	}
	feed(tea.KeyPressMsg{Code: 'y', Text: "y"})
	feed(tea.KeyPressMsg{Code: tea.KeyEnter})
	if len(done) != 1 || done[0].err != nil || done[0].info != "answered active · no pane, g continues it" {
		t.Fatalf("done %+v", done)
	}
	ps, err := plan.List(root, "alpha", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range ps {
		if p.Slug == "active" && !strings.HasSuffix(p.LastLog(), " ANSWER: y") {
			t.Errorf("last log %q", p.LastLog())
		}
	}
}

// TestBrowseKey: b says so without a PR, opens the only one, and with several asks, starting on
// the first open one.
func TestBrowseKey(t *testing.T) {
	_, cfg := setup(t)
	try := func(prs []string, keys ...tea.KeyPressMsg) (Model, []string) {
		t.Helper()
		m := loaded(t, cfg, "alpha/active.md")
		r := &run.Fake{Fn: func(string, []string) ([]byte, error) { return nil, nil }}
		m.r = r
		it, _ := m.list.SelectedItem().(item)
		it.p.PRs, it.p.Repo = prs, "o/r"
		m.states[ghpr.Key("o/r", "1")] = ghpr.PR{State: "MERGED"}
		m.states[ghpr.Key("o/r", "x/y#2")] = ghpr.PR{State: "OPEN"}
		m.states[ghpr.Key("o/r", "3")] = ghpr.PR{State: "OPEN"}
		var feed func(msg tea.Msg)
		feed = func(msg tea.Msg) {
			tm, cmd := m.Update(msg)
			m = tm.(Model)
			for _, next := range runCmd(cmd) {
				feed(next)
			}
		}
		cmd, _ := m.planKey(tea.KeyPressMsg{Code: 'b', Text: "b"}, it.p)
		for _, msg := range runCmd(cmd) {
			feed(msg)
		}
		for _, k := range keys {
			feed(k)
		}
		return m, r.Calls()
	}

	m, calls := try(nil)
	if m.footer != "active has no PRs" || len(calls) != 0 {
		t.Errorf("none: %q %q", m.footer, calls)
	}
	m, calls = try([]string{"1"})
	if m.footer != "opened #1" || !slices.Equal(calls, []string{"gh pr view 1 -R o/r --web"}) {
		t.Errorf("one: %q %q", m.footer, calls)
	}
	several := []string{"1", "x/y#2", "3"}
	m, calls = try(several)
	v := ansi.Strip(m.View().Content)
	for _, want := range []string{"Open which PR?", "#1 MERGED", "> x/y#2 OPEN", "#3 OPEN"} {
		if !strings.Contains(v, want) {
			t.Errorf("several: missing %q in\n%s", want, v)
		}
	}
	if len(calls) != 0 {
		t.Errorf("opened before a choice: %q", calls)
	}
	m, calls = try(several, tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.form != nil || m.footer != "opened x/y#2" || !slices.Equal(calls, []string{"gh pr view 2 -R x/y --web"}) {
		t.Errorf("chosen: %q %q", m.footer, calls)
	}
}

// TestBrowseFromList: b is no longer a page-up key, and reaches the selected plan.
func TestBrowseFromList(t *testing.T) {
	_, cfg := setup(t)
	m := loaded(t, cfg, "alpha/active.md")
	it, _ := m.list.SelectedItem().(item)
	m, cmd := press(m, "b")
	if len(it.p.PRs) == 0 && m.footer != it.p.Slug+" has no PRs" || len(it.p.PRs) > 0 && cmd == nil {
		t.Errorf("b did nothing: %q", m.footer)
	}
	if slices.Contains(m.list.KeyMap.PrevPage.Keys(), "b") {
		t.Error("b still pages up")
	}
}

// An unfetched or unknown PR hides only what depends on it: the agent's own needs still alert.
func TestNotifyWithUnknownPR(t *testing.T) {
	for _, state := range []string{ghpr.Unknown, pending} {
		_, cfg := setup(t)
		m := New(cfg, &run.Fake{Fn: func(string, []string) ([]byte, error) { return nil, nil }})
		m.plans = []plan.Plan{{Rel: "alpha/a.md", Project: "alpha", Slug: "a", Status: "active", Repo: "o/r", PRs: []string{"1"}}}
		m.status = map[string]string{"alpha/a": "active"}
		key := ghpr.Key("o/r", "1")
		m.states[key] = ghpr.PR{State: state}
		check := func(want string) {
			t.Helper()
			got := ""
			for _, msg := range drain(m.notify()) {
				got += fmt.Sprint(msg)
			}
			if (want == "") != (got == "") || !strings.Contains(got, want) {
				t.Errorf("PR %s: alert %q, want %q", state, got, want)
			}
		}
		check("") // the baseline
		m.plans[0].Body = "## Log\n- 2026-12-10 ASK: which one?\n"
		check("agent asks")
		check("")
		m.plans[0].Body = "## Log\n- 2026-12-10 ANSWER: that one\n"
		check("")
		m.tokens["alpha/a"] = cfg.HandoverTokens
		check("hand over")
		delete(m.tokens, "alpha/a")
		check("")
		m.ended["alpha/a"] = m.plans[0].LastLog()
		check("no log line")
		m.states[key] = ghpr.PR{State: "OPEN", Checks: "fail"}
		check("") // the first good answer is a baseline for the PR's part
		m.states[key] = ghpr.PR{State: "OPEN", Checks: "pass"}
		delete(m.ended, "alpha/a")
		check("")
		m.states[key] = ghpr.PR{State: "OPEN", Checks: "fail"}
		check("ci failed")
	}
}

// The sizes read at startup must not make a still unfetched PR's first state look like a change.
func TestContextBaselineBeforePRs(t *testing.T) {
	_, cfg := setup(t)
	m := New(cfg, &run.Fake{Fn: func(string, []string) ([]byte, error) { return nil, nil }})
	m.plans = []plan.Plan{{Rel: "alpha/a.md", Project: "alpha", Slug: "a", Status: "active", Repo: "o/r", PRs: []string{"1"}}}
	m.status = map[string]string{"alpha/a": "active"}
	key := ghpr.Key("o/r", "1")
	m.states[key] = ghpr.PR{State: pending}
	m.notify()
	tm, cmd := m.Update(ctxMsg{tokens: map[string]int{"alpha/a": cfg.HandoverTokens}})
	m = tm.(Model)
	if got := fmt.Sprint(drain(cmd)); strings.Contains(got, "underway:") {
		t.Errorf("alert for a size read at startup: %s", got)
	}
	m.states[key] = ghpr.PR{State: "OPEN", Checks: "fail"}
	if got := drain(m.notify()); len(got) != 0 {
		t.Errorf("alert on the first fetch: %v", got)
	}
}
