// Package ui is the Bubble Tea app: a plan list and a detail view.
package ui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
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
	keyNew     = key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "new plan"))
	keyEdit    = key.NewBinding(key.WithKeys("e"), key.WithHelp("e", "edit"))
	keyReady   = key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "set ready"))
	keyDone    = key.NewBinding(key.WithKeys("d"), key.WithHelp("d", "set done"))
	keyDrop    = key.NewBinding(key.WithKeys("x"), key.WithHelp("x", "set dropped"))

	setStatus = map[string]string{"r": "ready", "d": "done", "x": "dropped"}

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

// doneMsg reports a finished write or editor run; the list reloads after it.
type doneMsg struct {
	info string
	err  error
}

// newPlan holds the form's bound values; a pointer so huh keeps writing to it as the Model is copied.
type newPlan struct{ project, slug, title string }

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

	footer  string    // one line under the list: confirm prompt, result or error
	confirm string    // status awaiting y/n for cur, "" when not confirming
	form    *huh.Form // non-nil while the new-plan form is open
	draft   *newPlan
}

func New(root string, r run.Runner) Model {
	l := list.New(nil, list.NewDefaultDelegate(), 0, 0)
	l.Title = "plandeck"
	l.SetStatusBarItemName("plan", "plans")
	l.AdditionalShortHelpKeys = func() []key.Binding { return []key.Binding{keyOpen, keyRefresh} }
	l.AdditionalFullHelpKeys = func() []key.Binding {
		return []key.Binding{keyOpen, keyRefresh, keyAll, keyNew, keyEdit, keyReady, keyDone, keyDrop}
	}
	l.KeyMap.NextPage.SetKeys("right", "l", "pgdown", "f") // "d" is set done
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
		m.list.SetSize(msg.Width, msg.Height-1) // footer line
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

	case doneMsg:
		m.footer = msg.info
		if msg.err != nil {
			m.footer = "error: " + msg.err.Error()
		}
		m.gen++
		return m, m.load()

	case stateMsg:
		if msg.gen == m.gen {
			m.states[msg.key] = msg.state
			m.renderDetail()
		}
		return m, nil

	case tea.KeyPressMsg:
		if m.form != nil {
			return m.updateForm(msg)
		}
		if m.detail != nil {
			return m.updateDetail(msg)
		}
		if m.confirm != "" {
			st, p := m.confirm, m.cur
			m.confirm, m.footer = "", ""
			if msg.String() != "y" {
				return m, nil
			}
			return m, func() tea.Msg {
				return doneMsg{p.Rel + " set to " + st, plan.SetStatus(p.Path, st)}
			}
		}
		if m.list.SettingFilter() {
			break
		}
		m.footer = ""
		it, sel := m.list.SelectedItem().(item)
		switch {
		case key.Matches(msg, keyNew):
			cmd := m.openForm(it.p.Project) // own statement: it mutates m before m is returned
			return m, cmd
		case sel && key.Matches(msg, keyEdit):
			return m, editor(it.p.Path)
		case sel && key.Matches(msg, keyReady, keyDone, keyDrop):
			st := setStatus[msg.String()]
			if it.p.Status == st {
				m.footer = it.p.Rel + " is already " + st
				return m, nil
			}
			m.confirm, m.cur = st, it.p
			m.footer = fmt.Sprintf("set %s from %s to %s? y/n", it.p.Rel, it.p.Status, st)
			return m, nil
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
	if m.form != nil {
		return m.updateForm(msg)
	}
	var cmd tea.Cmd
	m.list, cmd = m.list.Update(msg)
	return m, cmd
}

func (m *Model) openForm(project string) tea.Cmd {
	m.draft = &newPlan{project: project}
	var projects []string
	if ds, err := os.ReadDir(m.root); err == nil {
		for _, d := range ds {
			if d.IsDir() && !strings.HasPrefix(d.Name(), ".") {
				projects = append(projects, d.Name())
			}
		}
	}
	notEmpty := func(s string) error {
		if strings.TrimSpace(s) == "" {
			return fmt.Errorf("required")
		}
		return nil
	}
	m.form = huh.NewForm(huh.NewGroup(
		huh.NewInput().Title("Project").Suggestions(projects).Value(&m.draft.project).Validate(notEmpty),
		huh.NewInput().Title("Slug").Value(&m.draft.slug).Validate(func(s string) error {
			if !plan.SlugRE.MatchString(s) {
				return fmt.Errorf("a-z 0-9 -, starting with a letter or digit")
			}
			return nil
		}),
		huh.NewInput().Title("Title").Value(&m.draft.title),
	)).WithShowHelp(true)
	return m.form.Init()
}

func (m Model) updateForm(msg tea.Msg) (tea.Model, tea.Cmd) {
	if k, ok := msg.(tea.KeyPressMsg); ok {
		switch k.String() {
		case "ctrl+c":
			return m, tea.Quit
		case "esc":
			m.form = nil
			return m, nil
		}
	}
	f, cmd := m.form.Update(msg)
	m.form = f.(*huh.Form)
	switch m.form.State {
	case huh.StateAborted:
		m.form = nil
		return m, nil
	case huh.StateCompleted:
		m.form = nil
		d, root := *m.draft, m.root
		return m, func() tea.Msg {
			project := strings.TrimSpace(d.project)
			f, err := plan.Create(root, project, d.slug, strings.TrimSpace(d.title), repoOf(root, project), time.Now())
			return doneMsg{"created " + f, err}
		}
	}
	return m, cmd
}

// repoOf borrows the repo from another plan in the project; "" for a new project.
// shortcut: guesses from siblings, switch to the PR 3 project table's origin when it exists.
func repoOf(root, project string) string {
	ps, _ := plan.List(root, project, true)
	for _, p := range ps {
		if p.Repo != "" {
			return p.Repo
		}
	}
	return ""
}

// editor suspends the TUI and opens path in $EDITOR (default nvim).
func editor(path string) tea.Cmd {
	args := strings.Fields(os.Getenv("EDITOR"))
	if len(args) == 0 {
		args = []string{"nvim"}
	}
	c := exec.Command(args[0], append(args[1:], path)...)
	return tea.ExecProcess(c, func(err error) tea.Msg { return doneMsg{"edited " + filepath.Base(path), err} })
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
	} else if m.form != nil {
		s = bold.Render("New plan") + "\n\n" + m.form.View()
	} else {
		s = m.list.View() + "\n" + m.footer
	}
	v := tea.NewView(s)
	v.AltScreen = true
	return v
}
