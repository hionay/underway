package ui

import (
	"fmt"
	"image/color"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hionay/underway/internal/plan"
)

func TestHeadline(t *testing.T) {
	long := strings.Repeat("word ", 20)
	for _, tc := range []struct{ in, head, rest string }{
		{"17 merged. Next: 18", "17 merged. Next: 18", ""}, // short: all headline
		{"17 merged. " + long, "17 merged.", strings.TrimSpace(long)},
		{"PR 19 updated (a; b): " + long, "PR 19 updated (a; b):", strings.TrimSpace(long)},
		{"Ran `a; b` and **c. d** in [x. y](z): " + long, "Ran `a; b` and **c. d** in [x. y](z):", strings.TrimSpace(long)},
		{"Fixed bot.go, e.g. the lock; " + long, "Fixed bot.go, e.g. the lock;", strings.TrimSpace(long)},
		{"PR 20: fixed 1-7; " + long, "PR 20: fixed 1-7;", strings.TrimSpace(long)}, // a label is no headline
		{long + ". x", long + ". x", ""},                                            // nothing to cut at in time
		{"ASK: this one? " + long, "ASK: this one? " + long, ""},
		{"ANSWER: yes. " + long, "ANSWER: yes. " + long, ""},
		{"Steps\n   1. a\n      b\n   2. c", "Steps", "   1. a\n      b\n   2. c"},
		{"Done. " + long + "\n  - a", "Done.", strings.TrimSpace(long) + "\n  - a"},
		{"Rebased after the merge of\n  PR 19; " + long, "Rebased after the merge of PR 19;", strings.TrimSpace(long)}, // hard-wrapped
		{"Left\n\n  a", "Left", "\n  a"},
		{"", "", ""},
	} {
		if head, rest := headline(tc.in); head != tc.head || rest != tc.rest {
			t.Errorf("%q:\n got %q, %q\nwant %q, %q", tc.in, head, rest, tc.head, tc.rest)
		}
	}
}

func TestTimeline(t *testing.T) {
	_, cfg := setup(t)
	m := loaded(t, cfg, "alpha/active.md")
	now := time.Date(2026, 12, 24, 18, 0, 0, 0, time.Local)
	entries := func(lines ...string) []plan.Entry {
		return plan.Plan{Body: "## Log\n" + strings.Join(lines, "\n")}.Entries()
	}
	details := "negation check removed and left to issue 6658, a new answer replaces the older one"
	es := entries("- 2026-12-20 Captured.", "- 2026-12-24 14:32 PR 19 updated: "+details, "- 2026-12-24 16:05 17 merged.")
	plain := func(s string) string {
		var out []string
		for l := range strings.SplitSeq(ansi.Strip(s), "\n") {
			out = append(out, strings.TrimRight(l, " "))
		}
		return strings.Join(out, "\n")
	}
	want := `Today · 2026-12-24
  16:05  17 merged.

  14:32  PR 19 updated:
         negation check removed and left to issue 6658, a new answer replaces
         the older one

4d ago · 2026-12-20
         Captured.`
	if got := plain(m.timeline(es, 80, now, "")); got != want { // the background is not known yet
		t.Errorf("no theme:\n%s\nwant:\n%s", got, want)
	}
	for _, bg := range []color.Color{color.Black, color.White} {
		tm, _ := m.Update(tea.BackgroundColorMsg{Color: bg})
		m = tm.(Model)
		got := m.timeline(es, 80, now, "")
		if plain(got) != want {
			t.Errorf("light=%v:\n%s\nwant:\n%s", m.light, plain(got), want)
		}
		r, g, b, _ := m.pal.dim.RGBA()
		dim := fmt.Sprintf("38;2;%d;%d;%d", r>>8, g>>8, b>>8)
		for l := range strings.SplitSeq(got, "\n") {
			if want := strings.Contains(l, "negation") || strings.Contains(l, "older"); strings.Contains(l, dim) != want {
				t.Errorf("light=%v: dim should be %v in %q", m.light, want, l)
			}
		}
		if got := m.timeline(entries("- 2026-12-24 14:32 ASK: "+details+"?"), 80, now, ""); strings.Contains(got, dim) {
			t.Errorf("light=%v: a dimmed ASK: %q", m.light, got)
		}
		for l := range strings.SplitSeq(m.timeline(es, 30, now, ""), "\n") {
			if w := ansi.StringWidth(l); w > 30 {
				t.Errorf("%d wide: %q", w, l)
			}
		}
	}

	var many []string
	for i := range logTail + 3 {
		many = append(many, fmt.Sprintf("- 2026-12-24 10:%02d entry%02d\n  more%02d", i, i, i))
	}
	got := plain(m.timeline(entries(many...), 80, now, ""))
	if strings.Contains(got, "entry02") || !strings.Contains(got, "entry03") || !strings.Contains(got, "more03") || strings.Count(got, "Today") != 1 {
		t.Errorf("want the last %d entries whole, under one day:\n%s", logTail, got)
	}
	if got := plain(m.timeline(entries("- a", "- b"), 80, now, "")); strings.Contains(got, "Undated") || strings.Index(got, "a") > strings.Index(got, "b") {
		t.Errorf("undated Log:\n%s", got)
	}
	if got := plain(m.timeline(entries("intro", "- 2027-01-01 x"), 80, now, "")); !strings.HasPrefix(got, "2027-01-01\n") || !strings.Contains(got, "Undated\n         intro") {
		t.Errorf("future date and leading text:\n%s", got)
	}
}

// TestTimelineMarkdown: rendering entries one by one must not break what spans them.
func TestTimelineMarkdown(t *testing.T) {
	_, cfg := setup(t)
	m := loaded(t, cfg, "alpha/active.md")
	tm, _ := m.Update(tea.BackgroundColorMsg{Color: color.Black})
	m = tm.(Model)
	show := func(why, log string) string {
		return ansi.Strip(m.detailContent(plan.Plan{Title: "T", Body: "## Why\n\n" + why + "\n\n## Log\n" + log}, 100, ""))
	}
	const url = "https://example.com/run"
	for name, got := range map[string]string{
		"defined in a later entry":     show("w", "- 2026-12-20 see [the run][1]\n- 2026-12-24 14:00 done\n\n[1]: "+url),
		"defined in the entry":         show("w", "- 2026-12-20 see [the run][1]\n\n  [1]: "+url),
		"defined four spaces deep":     show("w", "- 2026-12-20 see [the run][1]\n\n    [1]: "+url),
		"defined before an open fence": show("w\n\n[1]: "+url, "- 2026-12-20 see [the run][1]\n  ```\n  x"),
		"defined in Why":               show("w\n\n[1]: "+url, "- 2026-12-20 see [the run][1]"),
		"used in Why":                  show("see [the run][1]", "- 2026-12-20 a\n\n[1]: "+url),
	} {
		if strings.Contains(got, "[1]") || strings.Count(got, url) != 1 {
			t.Errorf("%s: link not resolved:\n%s", name, got)
		}
	}
	for _, text := range []string{"[^1]: See the docs page", "[Note]: remember to deploy it"} {
		for _, got := range []string{show(text, "- 2026-12-20 a\n- 2026-12-21 b"), show("w", "- 2026-12-20 a\n\n  "+text+"\n- 2026-12-21 b")} {
			if strings.Count(got, text) != 1 {
				t.Errorf("%q should show once:\n%s", text, got)
			}
		}
	}
	for _, head := range []string{"ASK: which one?", strings.Repeat("word ", 20)} {
		if got := show("w", "- 2026-12-20 "+head+"\n    - option a\n    - option b"); !strings.Contains(got, "• option a") || !strings.Contains(got, "• option b") {
			t.Errorf("a deep sub-list ran together:\n%s", got)
		}
	}
	got := show("w", "| PR | state |\n|----|-------|\n| 1 | open |\n\n- 2026-12-24 14:00 x")
	if strings.Contains(got, "|--") {
		t.Errorf("a table above the first entry is raw:\n%s", got)
	}
}
