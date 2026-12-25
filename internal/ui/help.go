package ui

import (
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

var keyHelp = key.NewBinding(key.WithKeys("?"), key.WithHelp("?", "help"))

// keyGroup is a named set of keys in the help screen.
type keyGroup struct {
	name string
	keys []key.Binding
}

func (m Model) keyGroups() []keyGroup {
	agent := []key.Binding{keyRun, keyBg, keyFocus, keyClose, keyHand, keyAnswer, keyAgent}
	for _, a := range m.cfg.Actions {
		agent = append(agent, key.NewBinding(key.WithKeys(a.Key), key.WithHelp(a.Key, a.Name)))
	}
	km := m.list.KeyMap
	return []keyGroup{
		{"Navigate", []key.Binding{km.CursorUp, km.CursorDown, km.PrevPage, km.NextPage, km.GoToStart, km.GoToEnd, km.Filter, keyOpen, keyBack, keyGroupBy,
			key.NewBinding(key.WithKeys("ctrl+u", "ctrl+d"), key.WithHelp("ctrl+u/d", "scroll detail")), keyPreview, keyHelp, km.Quit}},
		{"Plan", []key.Binding{keyNew, keyEdit, keyReady, keyDone, keyDrop, keyDraft, keyUndo, keyBrowse, keyAll, keyRefresh}},
		{"Agent", agent},
	}
}

// helpView lays the groups out side by side while they fit w, then wraps to a new row.
func helpView(groups []keyGroup, w int) string {
	const gap = 4
	blocks := make([][]string, len(groups))
	widths := make([]int, len(groups))
	for i, g := range groups {
		keyW, descW := 0, 0
		for _, k := range g.keys {
			keyW, descW = max(keyW, ansi.StringWidth(k.Help().Key)), max(descW, ansi.StringWidth(k.Help().Desc))
		}
		blocks[i] = []string{strong.Render(g.name)}
		for _, k := range g.keys {
			h := k.Help()
			blocks[i] = append(blocks[i], keyStyle.Render(h.Key)+strings.Repeat(" ", keyW-ansi.StringWidth(h.Key))+"  "+faint.Render(h.Desc))
		}
		widths[i] = max(ansi.StringWidth(g.name), keyW+2+descW)
	}
	var rows []string
	for start := 0; start < len(blocks); {
		end, used := start, 0
		for end < len(blocks) && (end == start || used+gap+widths[end] <= w) {
			if end > start {
				used += gap
			}
			used += widths[end]
			end++
		}
		height := 0
		for _, b := range blocks[start:end] {
			height = max(height, len(b))
		}
		for l := range height {
			var line strings.Builder
			for i := start; i < end; i++ {
				cell := ""
				if l < len(blocks[i]) {
					cell = blocks[i][l]
				}
				line.WriteString(cell)
				if i < end-1 {
					line.WriteString(strings.Repeat(" ", widths[i]-ansi.StringWidth(cell)+gap))
				}
			}
			rows = append(rows, ansi.Truncate(line.String(), w, "…"))
		}
		rows = append(rows, "")
		start = end
	}
	return strings.TrimRight(strings.Join(rows, "\n"), "\n")
}

func (m *Model) openHelp() {
	vp := viewport.New()
	m.help = &vp
	m.renderHelp()
}

// renderHelp sizes the help viewport to the terminal and fills it, again after a resize or theme change.
func (m *Model) renderHelp() {
	if m.help == nil {
		return
	}
	m.help.SetWidth(m.contentWidth())
	m.help.SetHeight(max(1, m.height-2))
	m.help.SetContent(helpView(m.keyGroups(), m.contentWidth()))
}

// updateHelp: ? or esc closes the help screen, ctrl+c quits, any other key scrolls it.
func (m Model) updateHelp(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case msg.String() == "ctrl+c":
		return m, tea.Quit
	case key.Matches(msg, keyHelp) || msg.String() == "esc":
		m.help = nil
		return m, nil
	}
	vp, cmd := m.help.Update(msg)
	m.help = &vp
	return m, cmd
}

func (m Model) helpScreen() string {
	w := m.contentWidth()
	f := m.footerLines(w, "", "? or esc closes")
	h := max(1, m.height-1-len(strings.Split(f, "\n")))
	d := *m.help
	d.SetHeight(h)
	return screen([]string{m.header(w, "")}, d.View(), h, f)
}
