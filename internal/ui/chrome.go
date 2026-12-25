package ui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/list"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hionay/underway/internal/ghpr"
	"github.com/hionay/underway/internal/launch"
	"github.com/hionay/underway/internal/panes"
)

// margin is the blank columns on each side of the list, detail and help screens.
const margin = 2

// splitMin is the terminal width from which the list shares the screen with a preview.
const splitMin = 140

// contentWidth is the width of everything between the margins: header, footer, detail and help.
func (m Model) contentWidth() int { return max(1, m.width-2*margin) }

// previewMin is the narrowest the preview gets when the list widens to fit its rows.
const previewMin = 72 // a common prose wrap width; lower squeezes the markdown

// split reports whether the list shares the screen with a preview.
func (m Model) split() bool { return m.width >= splitMin && !m.noPreview }

// listWidth is the width of the list's boxes. Beside the preview it is as wide as its rows need,
// at least 45% of the content and leaving the preview previewMin columns. It fits all items, not
// only the filtered ones, so the divider stays put while you type a filter.
func (m Model) listWidth() int {
	cw := m.contentWidth()
	if !m.split() {
		return cw
	}
	return max(cw*45/100, min(fitWidth(m.list.Items()), cw-5-previewMin))
}

// splitBody puts the preview of the selected plan to the right of the list's body lines, in a box
// as tall as the body whose top lines up with the list's first box.
func (m Model) splitBody(left string, bodyH int) string {
	lw := m.listWidth()
	pw := m.contentWidth() - lw - 5 // " " gap, then "│ " and " │"
	var prev []string
	if it, ok := m.list.SelectedItem().(item); ok {
		prev = strings.Split(m.detailContent(it.p, pw, ""), "\n")
		for len(prev) > 0 && strings.TrimSpace(ansi.Strip(prev[len(prev)-1])) == "" {
			prev = prev[:len(prev)-1] // Glamour's trailing blank lines are not "more"
		}
	}
	cut := bodyH > 3 && len(prev) > bodyH-2 // the box's last inner line says what is below
	frame := lipgloss.NewStyle().Foreground(m.rs.NormalDesc.GetForeground())
	lines := strings.Split(left, "\n")
	out := make([]string, 0, bodyH)
	for i := range bodyH {
		l, p := "", ""
		if i < len(lines) {
			l = lines[i]
		}
		switch {
		case i == 0:
			p = frame.Render("╭" + strings.Repeat("─", pw+2) + "╮")
		case i == bodyH-1 && bodyH > 1:
			p = frame.Render("╰" + strings.Repeat("─", pw+2) + "╯")
		default:
			if cut && i == bodyH-2 {
				p = faint.Render(fmt.Sprintf("↓ %d more lines", len(prev)-(bodyH-3)))
			} else if i-1 < len(prev) {
				p = ansi.Truncate(prev[i-1], pw, "")
			}
			p = frame.Render("│") + " " + p + strings.Repeat(" ", max(0, pw-ansi.StringWidth(p))) + " " + frame.Render("│")
		}
		out = append(out, l+strings.Repeat(" ", max(0, lw-ansi.StringWidth(l)))+" "+p)
	}
	return strings.Join(out, "\n")
}

// bar is one line w wide: left in faint, truncated with "…" so right stays; right flush right.
// A right side that leaves no room for left is dropped.
func bar(w int, left, right string) string {
	if ansi.StringWidth(right)+1 >= w {
		right = ""
	}
	if right == "" {
		return keyHints(ansi.Truncate(left, w, "…"))
	}
	left = ansi.Truncate(left, w-ansi.StringWidth(right)-1, "…")
	gap := w - ansi.StringWidth(left) - ansi.StringWidth(right)
	return keyHints(left) + strings.Repeat(" ", gap) + keyHints(right)
}

// keyHints draws "k desc · k desc" with each key in keyStyle, so keys stand out from their faint descriptions.
func keyHints(s string) string {
	parts := strings.Split(s, " · ")
	for i, p := range parts {
		if k, d, ok := strings.Cut(p, " "); ok {
			parts[i] = keyStyle.Render(k) + faint.Render(" "+d)
		} else {
			parts[i] = faint.Render(p) // a lone "…" left by truncation
		}
	}
	return strings.Join(parts, faint.Render(" · "))
}

// header is the top line: the app name, its version except in the detail view, "› crumb", and on the right how many plans
// need you, in faint text what the list holds, PR loading or staleness (see prStatus), a
// non-default agent, auto-run's plan panes out of its cap while on, and the monthly retro. When all of it
// doesn't fit, the version goes first, then the right side.
func (m Model) header(w int, crumb string) string {
	if crumb != "" {
		crumb = " › " + crumb
	}
	left, styled := "underway"+crumb, strong.Render("underway")+faint.Render(crumb)
	var parts []string
	needs := ""
	if m.detail == nil && m.help == nil {
		n, all := len(m.list.VisibleItems()), len(m.list.Items())
		c := 0
		for _, it := range m.list.Items() {
			if x := it.(item); x.need() != "" {
				c++
			}
		}
		if c > 0 {
			needs = fmt.Sprintf("%d need you", c)
		}
		switch {
		case m.list.FilterState() != list.Unfiltered:
			parts = append(parts, fmt.Sprintf("%d of %d", n, all))
		case all == 1:
			parts = append(parts, "1 plan")
		default:
			parts = append(parts, fmt.Sprintf("%d plans", all))
		}
	}
	var keys []string
	for _, p := range m.plans {
		for _, pr := range p.PRs {
			keys = append(keys, ghpr.Key(p.Repo, pr))
		}
	}
	prAt := -1 // where the PR part is, so a long reason can give way before the rest is dropped
	if s := prStatus(slices.Compact(slices.Sorted(slices.Values(keys))), m.states, m.seen, m.kept, m.prErr, time.Now()); s != "" {
		prAt = len(parts)
		parts = append(parts, s)
	}
	if m.agent != "" && m.agent != "claude" {
		parts = append(parts, m.agent)
	}
	if m.cfg.AutoRun > 0 && panes.Available() {
		parts = append(parts, fmt.Sprintf("auto %d/%d", launch.Running(m.plans, m.panes), m.cfg.AutoRun))
	}
	if m.StaleSkills {
		parts = append(parts, "skills missing: underway install-skills")
	}
	lw := ansi.StringWidth(left)
	if lw > w {
		return ansi.Truncate(styled, w, "…")
	}
	build := func() string {
		right := faint.Render(strings.Join(parts, " · "))
		if m.retro {
			if len(parts) > 0 {
				right += faint.Render(" · ")
			}
			right += keyHints("m retro due")
		}
		if needs != "" {
			right = yellow.Bold(true).Render(needs) + faint.Render(" · ") + right
		}
		return right
	}
	right := build()
	rw := ansi.StringWidth(right)
	// a PR reason is the only part of unbounded length: cut it, down to "PRs ? ab…", before dropping the whole right side
	if over := lw + 2 + rw - w; over > 0 && prAt >= 0 && strings.HasPrefix(parts[prAt], "PRs ? ") {
		if keep := ansi.StringWidth(parts[prAt]) - over; keep >= len("PRs ? ")+3 {
			parts[prAt] = ansi.Truncate(parts[prAt], keep, "…")
			right = build()
			rw = ansi.StringWidth(right)
		}
	}
	noRight := len(parts) == 0 && !m.retro
	if v := " " + m.Version; m.Version != "" && (m.detail == nil || m.help != nil) && (lw+len(v)+2+rw <= w || noRight && lw+len(v) <= w) {
		styled = strong.Render("underway") + faint.Render(v+crumb)
		lw += len(v)
	}
	if noRight || lw+2+rw > w {
		return styled
	}
	return styled + strings.Repeat(" ", w-lw-rw) + right
}

// prStatus is the header's PR part: "PRs got/total" while a PR has not answered yet, else
// "PRs ? <why>" with the first failing PR's error, else "PRs 8m old" once a kept state's last good
// answer is 2 minutes old or more, else "".
func prStatus(keys []string, states map[string]ghpr.PR, seen map[string]time.Time, kept map[string]bool, prErr map[string]string, now time.Time) string {
	got := 0
	var oldest time.Time
	for _, k := range keys {
		if states[k].State != pending {
			got++
		}
		if kept[k] && (oldest.IsZero() || seen[k].Before(oldest)) {
			oldest = seen[k]
		}
	}
	if got < len(keys) {
		return fmt.Sprintf("PRs %d/%d", got, len(keys))
	}
	for _, k := range keys {
		if why := prErr[k]; why != "" && (kept[k] || states[k].State == ghpr.Unknown) {
			return "PRs ? " + why
		}
	}
	switch age := now.Sub(oldest); {
	case oldest.IsZero() || age < 2*time.Minute:
		return ""
	case age < time.Hour:
		return fmt.Sprintf("PRs %dm old", int(age.Minutes()))
	default:
		return fmt.Sprintf("PRs %dh old", int(age.Hours()))
	}
}

// screen stacks top, body (padded or cut to bodyH lines) and footer, each line indented by the margin.
func screen(top []string, body string, bodyH int, footer string) string {
	lines := append([]string{}, top...)
	b := strings.Split(body, "\n")
	for i := range bodyH {
		if i < len(b) {
			lines = append(lines, b[i])
		} else {
			lines = append(lines, "")
		}
	}
	lines = append(lines, strings.Split(footer, "\n")...)
	pad := strings.Repeat(" ", margin)
	for i, l := range lines {
		lines[i] = pad + l
	}
	return strings.Join(lines, "\n")
}

// rowsHeight is the list's body height with a one-line footer.
func (m Model) rowsHeight() int {
	h := m.height - 2
	if m.list.FilterState() != list.Unfiltered {
		h--
	}
	return max(1, h)
}

// keepVisible moves the list's scroll position only as far as the selected row needs.
func (m *Model) keepVisible() {
	m.top = scroll(spans(m.list.VisibleItems(), m.list.FilterState() == list.Unfiltered), m.list.Index(), m.top, m.rowsHeight())
}

// rowAt is the index among the visible rows of the row drawn at screen cell x, y, or -1.
// It mirrors listScreen's layout: the header, the filter line, the body, the footer.
func (m Model) rowAt(x, y int) int {
	if x < margin || x >= margin+m.listWidth() {
		return -1
	}
	topH, footH := 1, 1
	if m.list.FilterState() != list.Unfiltered {
		topH++
	}
	if m.footer != "" {
		footH = lipgloss.Height(m.footerLines(m.contentWidth(), "", ""))
	}
	bodyH := max(1, m.height-topH-footH)
	if y -= topH; y < 0 || y >= bodyH {
		return -1
	}
	sp := spans(m.list.VisibleItems(), m.list.FilterState() == list.Unfiltered)
	line := scroll(sp, m.list.Index(), m.top, bodyH) + y
	for i, r := range sp {
		if line >= r.start && line < r.end {
			return i
		}
	}
	return -1
}

// footerLines is m.footer wrapped to w, or the one-line footer left and right.
func (m Model) footerLines(w int, left, right string) string {
	if m.footer != "" {
		return lipgloss.NewStyle().Width(w).Render(m.footer) // wrap: a long path or error must not be cut off
	}
	return bar(w, left, right)
}

// listScreen is the list: header, the filter line, the rows and the footer.
func (m Model) listScreen() string {
	w := m.contentWidth()
	crumb := ""
	if m.byProject {
		crumb = "by project"
	}
	top := []string{m.header(w, crumb)}
	left, right := "n new plan", "? help · q quit"
	if it, ok := m.list.SelectedItem().(item); ok {
		left = "enter detail · " + hintLine(m.hints(it.p))
	}
	switch m.list.FilterState() {
	case list.Filtering:
		top = append(top, m.list.FilterInput.View())
		left, right = "enter keep filter · esc clear", ""
	case list.FilterApplied:
		top = append(top, keyHints(ansi.Truncate("/ "+m.list.FilterValue()+" · esc clears", w, "…")))
	}
	f := m.footerLines(w, left, right)
	bodyH := max(1, m.height-len(top)-lipgloss.Height(f))
	body := listBody(m.list, m.rs, m.top, m.listWidth(), bodyH)
	if m.split() {
		body = m.splitBody(body, bodyH)
	}
	return screen(top, body, bodyH, f)
}
