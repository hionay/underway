// Package ui is the Bubble Tea app: a plan list and a detail view.
package ui

import (
	"context"
	"fmt"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/hionay/plandeck/internal/ghpr"
	"github.com/hionay/plandeck/internal/plan"
	"github.com/hionay/plandeck/internal/run"
)

// pending is shown for a PR whose state has not arrived yet.
const pending = "…"

const logTail = 10

var (
	keyOpen    = key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "detail"))
	keyRefresh = key.NewBinding(key.WithKeys("R"), key.WithHelp("R", "refresh"))
	keyAll     = key.NewBinding(key.WithKeys("A"), key.WithHelp("A", "show done/dropped"))
	keyBack    = key.NewBinding(key.WithKeys("esc", "q", "backspace"), key.WithHelp("esc", "back"))

	bold  = lipgloss.NewStyle().Bold(true)
	faint = lipgloss.NewStyle().Faint(true)
)

type plansMsg struct {
	gen   int
	plans []plan.Plan
	err   error
}

type stateMsg struct {
	gen        int
	key, state string
}

type item struct {
	p      plan.Plan
	states map[string]string
}

func (i item) Title() string { return i.p.Title }
func (i item) Description() string {
	return fmt.Sprintf("%-8s %s%s", i.p.Status, i.p.Rel, prLine(i.p, i.states))
}
func (i item) FilterValue() string { return i.p.Rel + " " + i.p.Title + " " + i.p.Status }

func prLine(p plan.Plan, states map[string]string) string {
	var b strings.Builder
	for _, pr := range p.PRs {
		s, ok := states[ghpr.Key(p.Repo, pr)]
		if !ok {
			s = pending
		}
		fmt.Fprintf(&b, " #%s:%s", pr, s)
	}
	return b.String()
}

type Model struct {
	root   string
	r      run.Runner
	list   list.Model
	states map[string]string
	all    bool
	gen    int // bumped on every load so late gh answers from an old load are dropped

	detail *viewport.Model // non-nil while the detail view is open
	cur    plan.Plan
}

func New(root string, r run.Runner) Model {
	l := list.New(nil, list.NewDefaultDelegate(), 0, 0)
	l.Title = "plandeck"
	l.SetStatusBarItemName("plan", "plans")
	l.AdditionalShortHelpKeys = func() []key.Binding { return []key.Binding{keyOpen, keyRefresh} }
	l.AdditionalFullHelpKeys = func() []key.Binding { return []key.Binding{keyOpen, keyRefresh, keyAll} }
	return Model{root: root, r: r, list: l, states: map[string]string{}}
}

func (m Model) Init() tea.Cmd { return tea.Batch(m.load(), tea.RequestBackgroundColor) }

func (m Model) load() tea.Cmd {
	root, all, gen := m.root, m.all, m.gen
	return func() tea.Msg {
		ps, err := plan.List(root, "*", all)
		return plansMsg{gen, ps, err}
	}
}

func (m Model) fetch(gen int, repo, pr string) tea.Cmd {
	return func() tea.Msg {
		return stateMsg{gen, ghpr.Key(repo, pr), ghpr.State(context.Background(), m.r, repo, pr)}
	}
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.list.SetSize(msg.Width, msg.Height)
		if m.detail != nil {
			m.detail.SetWidth(msg.Width)
			m.detail.SetHeight(msg.Height - 1)
			m.renderDetail()
		}
		return m, nil

	case tea.BackgroundColorMsg:
		dark := msg.IsDark()
		m.list.Styles = list.DefaultStyles(dark)
		d := list.NewDefaultDelegate()
		d.Styles = list.NewDefaultItemStyles(dark)
		m.list.SetDelegate(d)
		return m, nil

	case plansMsg:
		if msg.gen != m.gen {
			return m, nil
		}
		if msg.err != nil {
			return m, m.list.NewStatusMessage("error: " + msg.err.Error())
		}
		m.states = map[string]string{}
		items := make([]list.Item, len(msg.plans))
		cmds := []tea.Cmd{}
		seen := map[string]bool{}
		for i, p := range msg.plans {
			items[i] = item{p, m.states}
			for _, pr := range p.PRs {
				if k := ghpr.Key(p.Repo, pr); !seen[k] {
					seen[k] = true
					cmds = append(cmds, m.fetch(m.gen, p.Repo, pr))
				}
			}
		}
		cmds = append(cmds, m.list.SetItems(items))
		return m, tea.Batch(cmds...)

	case stateMsg:
		if msg.gen == m.gen {
			m.states[msg.key] = msg.state
			m.renderDetail()
		}
		return m, nil

	case tea.KeyPressMsg:
		if m.detail != nil {
			return m.updateDetail(msg)
		}
		if m.list.SettingFilter() {
			break
		}
		switch {
		case key.Matches(msg, keyOpen):
			if it, ok := m.list.SelectedItem().(item); ok {
				vp := viewport.New(viewport.WithWidth(m.list.Width()), viewport.WithHeight(m.list.Height()-1))
				m.detail, m.cur = &vp, it.p
				m.renderDetail()
			}
			return m, nil
		case key.Matches(msg, keyRefresh):
			m.gen++
			return m, m.load()
		case key.Matches(msg, keyAll):
			m.all = !m.all
			m.gen++
			return m, m.load()
		}
	}
	var cmd tea.Cmd
	m.list, cmd = m.list.Update(msg)
	return m, cmd
}

func (m Model) updateDetail(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case msg.String() == "ctrl+c":
		return m, tea.Quit
	case key.Matches(msg, keyBack):
		m.detail = nil
		return m, nil
	}
	vp, cmd := m.detail.Update(msg)
	m.detail = &vp
	return m, cmd
}

func (m *Model) renderDetail() {
	if m.detail == nil {
		return
	}
	p := m.cur
	var b strings.Builder
	b.WriteString(bold.Render(p.Title) + "\n")
	b.WriteString(faint.Render(strings.Join([]string{p.Status, p.Rel, p.Repo}, " · ")) + "\n")
	if len(p.BlockedBy) > 0 {
		b.WriteString("blocked by: " + strings.Join(p.BlockedBy, ", ") + "\n")
	}
	if len(p.PRs) > 0 {
		b.WriteString("PRs:" + prLine(p, m.states) + "\n")
	}
	why, dec := p.Section("Why"), p.Section("Decisions")
	if why == "" && dec == "" { // plans not written to the template: show the whole body
		b.WriteString("\n" + strings.TrimSpace(p.Body) + "\n")
	}
	for _, st := range [][2]string{{"Why", why}, {"Decisions", dec}} {
		if st[1] != "" {
			b.WriteString("\n" + bold.Render("## "+st[0]) + "\n" + st[1] + "\n")
		}
	}
	if t := p.Section("Log"); t != "" {
		lines := strings.Split(t, "\n")
		lines = lines[max(0, len(lines)-logTail):]
		b.WriteString("\n" + bold.Render("## Log") + "\n" + strings.Join(lines, "\n") + "\n")
	}
	// Word wrap here; the viewport's SoftWrap breaks mid-word.
	m.detail.SetContent(lipgloss.NewStyle().Width(m.detail.Width()).Render(b.String()))
}

func (m Model) View() tea.View {
	var s string
	if m.detail != nil {
		s = m.detail.View() + "\n" + faint.Render("esc back · j/k scroll · ctrl+c quit")
	} else {
		s = m.list.View()
	}
	v := tea.NewView(s)
	v.AltScreen = true
	return v
}
