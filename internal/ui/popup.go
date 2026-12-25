package ui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// popupMax is the most columns of text a popup shows.
const popupMax = 72

// popupWidth is the width of a popup's text: the window less border, padding and a margin of one.
func (m Model) popupWidth() int {
	if m.width == 0 {
		return popupMax
	}
	return max(1, min(popupMax, m.width-6))
}

// popupWrap word wraps s to the popup's text width.
func (m Model) popupWrap(s string) string {
	return lipgloss.NewStyle().Width(m.popupWidth()).Render(s)
}

// popupBodyHeight is how many body lines fit a popup with this hint: the window less the
// border, the title, two blank lines and the hint. 0 is no limit, before the first window size.
func (m Model) popupBodyHeight(hint string) int {
	if m.height == 0 {
		return 0
	}
	return max(1, m.height-5-lipgloss.Height(m.popupWrap(hint)))
}

// popup draws a centered box over bg, which it dims. The caller wraps body; lines past the
// window's height are cut and the last one left is "…", so the hint always shows.
func (m Model) popup(bg, title, body, hint string) string {
	w := m.popupWidth()
	lines := strings.Split(body, "\n")
	if h := m.popupBodyHeight(hint); h > 0 && len(lines) > h {
		lines = append(lines[:h-1], faint.Render("…"))
	}
	for i, l := range lines {
		lines[i] = ansi.Truncate(l, w, "…")
	}
	box := popupStyle.Width(w + popupStyle.GetHorizontalFrameSize()).Render(strings.Join([]string{
		bold.Render(ansi.Truncate(title, w, "…")), "", strings.Join(lines, "\n"), "", m.popupWrap(hint),
	}, "\n"))
	if m.width == 0 || m.height == 0 {
		return box
	}
	dim := strings.Split(bg, "\n")
	for i, l := range dim {
		dim[i] = faint.Render(ansi.Strip(l))
	}
	x, y := max(0, (m.width-lipgloss.Width(box))/2), max(0, (m.height-lipgloss.Height(box))/2)
	return lipgloss.NewCanvas(m.width, m.height).Compose(lipgloss.NewCompositor(
		lipgloss.NewLayer(strings.Join(dim, "\n")),
		lipgloss.NewLayer(box).X(x).Y(y).Z(1),
	)).Render()
}

// prompting reports whether a popup is open; the mouse does nothing then.
func (m Model) prompting() bool {
	return m.form != nil || m.closing != nil || m.confirm != "" || m.quitArmed
}

// overlay puts the open prompt, if any, over the screen s.
func (m Model) overlay(s string) string {
	switch {
	case m.form != nil:
		hint := keyHints("esc cancel")
		return m.popup(s, m.title, m.formBody(m.popupBodyHeight(hint)), hint)
	case m.closing != nil:
		body, hint := m.viewClose()
		return m.popup(s, "Finish "+m.closing.p.Rel, body, hint)
	case m.confirm != "":
		return m.popup(s, "Set "+m.confirm+"?", m.popupWrap(m.cur.Rel+"\n"+m.cur.Status+" → "+m.confirm+m.statusOnly()),
			keyHints("y set "+m.confirm)+faint.Render(" · any other key cancels"))
	case m.quitArmed:
		return m.popup(s, "Quit?", m.popupWrap("A handover is waiting for its Log line. Quitting drops it; the pane stays open."),
			keyHints("q quit")+faint.Render(" · any other key cancels"))
	}
	return s
}

// statusOnly is the confirm popup's note for done and dropped: what they leave behind, if
// anything, and how to see the plan again. "" for other statuses.
func (m Model) statusOnly() string {
	if m.confirm != "done" && m.confirm != "dropped" {
		return ""
	}
	const hidden = "A shows done and dropped plans."
	left := m.leftovers(m.cur)
	if len(left) == 0 {
		return "\n\n" + hidden
	}
	verb := " stays"
	if len(left) > 1 {
		verb = " stay"
	}
	return "\n\nStatus only: its " + strings.Join(left, " and ") + verb + ". c (finish) cleans up afterwards. " + hidden
}

// formBody is the form's view in at most h lines when it has a validation error or formFit. huh puts the
// error where its one help line was, below a blank line, and it may wrap: the lines above that
// give way, not the error.
func (m Model) formBody(h int) string {
	v := m.form.View()
	lines := strings.Split(v, "\n")
	if h == 0 || len(lines) <= h {
		return v
	}
	if len(m.form.Errors()) == 0 {
		if m.formFit != nil { // what is left over is huh's help, and the input must not become "…"
			return strings.Join(lines[:h], "\n")
		}
		return v
	}
	i := len(lines) - 1
	for i > 0 && strings.TrimSpace(ansi.Strip(lines[i-1])) != "" {
		i--
	}
	errs := lines[i:]
	return strings.Join(append(lines[:max(0, h-len(errs))], errs...), "\n")
}

// sizeForm fits the open form in the popup; the 7 rows left out are the border, the title,
// two blank lines, the hint and huh's own help line.
func (m *Model) sizeForm() tea.Cmd {
	if m.form == nil || m.width == 0 || m.height == 0 {
		return nil
	}
	if m.formFit != nil {
		m.formFit(*m)
	}
	w := m.popupWidth()
	f, cmd := m.form.WithWidth(w).Update(tea.WindowSizeMsg{Width: w, Height: max(3, m.height-7)})
	m.form = f.(*huh.Form)
	return cmd
}
