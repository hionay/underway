package ui

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/list"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// margin is the blank columns on each side of the list, detail and help screens.
const margin = 2

// listWidth is the width of the list's boxes.
func (m Model) listWidth() int { return max(1, m.width-2*margin) }

// bar is one line w wide: left in faint, truncated with "…" so right stays; right flush right.
// A right side that leaves no room for left is dropped.
func bar(w int, left, right string) string {
	if ansi.StringWidth(right)+1 >= w {
		right = ""
	}
	if right == "" {
		return faint.Render(ansi.Truncate(left, w, "…"))
	}
	left = ansi.Truncate(left, w-ansi.StringWidth(right)-1, "…")
	gap := w - ansi.StringWidth(left) - ansi.StringWidth(right)
	return faint.Render(left) + strings.Repeat(" ", gap) + faint.Render(right)
}

// header is the top line: the app name, or "plandeck › crumb", and on the right in faint text what
// the list holds, a non-default agent and the monthly retro. It drops the right side when both don't fit.
func (m Model) header(w int, crumb string) string {
	left := "plandeck"
	if crumb != "" {
		left += " › " + crumb
	}
	var parts []string
	if crumb == "" && m.detail == nil && m.help == nil {
		n, all := len(m.list.VisibleItems()), len(m.list.Items())
		switch {
		case m.list.FilterState() != list.Unfiltered:
			parts = append(parts, fmt.Sprintf("%d of %d", n, all))
		case all == 1:
			parts = append(parts, "1 plan")
		default:
			parts = append(parts, fmt.Sprintf("%d plans", all))
		}
	}
	if m.agent != "" && m.agent != "claude" {
		parts = append(parts, m.agent)
	}
	if m.retro {
		parts = append(parts, "retro due · m")
	}
	right := strings.Join(parts, " · ")
	lw, rw := ansi.StringWidth(left), ansi.StringWidth(right)
	if lw > w {
		return accent.Bold(true).Render(ansi.Truncate(left, w, "…"))
	}
	if right == "" || lw+2+rw > w {
		return accent.Bold(true).Render(left)
	}
	return accent.Bold(true).Render(left) + strings.Repeat(" ", w-lw-rw) + faint.Render(right)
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

// footerLines is m.footer wrapped to w, or the one-line footer left and right.
func (m Model) footerLines(w int, left, right string) string {
	if m.footer != "" {
		return lipgloss.NewStyle().Width(w).Render(m.footer) // wrap: a long path or error must not be cut off
	}
	return bar(w, left, right)
}

// listScreen is the list: header, the filter line, the rows and the footer.
func (m Model) listScreen() string {
	w := m.listWidth()
	top := []string{m.header(w, "")}
	left, right := "n new plan", "? help · q quit"
	if it, ok := m.list.SelectedItem().(item); ok {
		left = "enter detail · " + hintLine(m.hints(it.p))
	}
	switch m.list.FilterState() {
	case list.Filtering:
		top = append(top, m.list.FilterInput.View())
		left, right = "enter keep filter · esc clear", ""
	case list.FilterApplied:
		top = append(top, faint.Render(ansi.Truncate("/ "+m.list.FilterValue()+" · esc clears", w, "…")))
	}
	f := m.footerLines(w, left, right)
	bodyH := max(1, m.height-len(top)-lipgloss.Height(f))
	return screen(top, listBody(m.list, m.rs, m.top, w, bodyH), bodyH, f)
}
