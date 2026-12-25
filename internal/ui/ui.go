// Package ui is the Bubble Tea app: a plan list, a detail view, and the launch keys.
package ui

import (
	"context"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/glamour/v2"
	gansi "charm.land/glamour/v2/ansi"
	"charm.land/glamour/v2/styles"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/hionay/underway/internal/config"
	"github.com/hionay/underway/internal/ghpr"
	"github.com/hionay/underway/internal/gitx"
	"github.com/hionay/underway/internal/launch"
	"github.com/hionay/underway/internal/panes"
	"github.com/hionay/underway/internal/plan"
	"github.com/hionay/underway/internal/run"
	"github.com/hionay/underway/internal/tag"
	"github.com/hionay/underway/internal/transcript"
)

// pending is shown for a PR whose state has not arrived yet.
const pending = "…"

const (
	logTail  = 10
	paneTail = 20
	tailTick = 3 * time.Second
	// reloadTick polls the plan files; prTick refreshes PRs that can still change.
	reloadTick = 3 * time.Second
	prTick     = time.Minute
	// handoverWait bounds the wait for the agent's Log line; after it the pane is left open.
	handoverWait = 15 * time.Minute
)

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
	keyDraft   = key.NewBinding(key.WithKeys("u"), key.WithHelp("u", "set draft"))
	keyUndo    = key.NewBinding(key.WithKeys("z"), key.WithHelp("z", "undo status change"))
	keyRun     = key.NewBinding(key.WithKeys("g"), key.WithHelp("g", "run in a pane"))
	keyBg      = key.NewBinding(key.WithKeys("G"), key.WithHelp("G", "run in background"))
	keyFocus   = key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "focus pane"))
	keyClose   = key.NewBinding(key.WithKeys("c"), key.WithHelp("c", "finish + clean up"))
	keyHand    = key.NewBinding(key.WithKeys("h"), key.WithHelp("h", "handover"))
	keyAnswer  = key.NewBinding(key.WithKeys("i"), key.WithHelp("i", "answer"))
	keyBrowse  = key.NewBinding(key.WithKeys("b"), key.WithHelp("b", "open PR"))
	keyAgent   = key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "switch agent"))
	keyPreview = key.NewBinding(key.WithKeys("p"), key.WithHelp("p", "hide/show preview"))
	keyGroupBy = key.NewBinding(key.WithKeys("o"), key.WithHelp("o", "group by project/status"))

	setStatus = map[string]string{"r": "ready", "d": "done", "x": "dropped", "u": "draft"}
)

type plansMsg struct {
	gen    int
	plans  []plan.Plan
	status map[string]string // every plan's status by project/slug, also the ones not listed
	err    error
}

type stateMsg struct {
	gen int
	key string
	pr  ghpr.PR
}

// stampMsg carries plan.Stamp from the reload poll.
type stampMsg struct{ s string }

type prTickMsg struct{}

// doneMsg reports a finished write, editor run or launch; the list reloads after it.
type doneMsg struct {
	info string
	err  error
}

// statusMsg reports a finished status change; it is a doneMsg that also carries its undo, nil for none.
type statusMsg struct {
	done doneMsg
	undo *undo
}

// undo is the last status change made here: z sets the plan back to from while its status is still to.
type undo struct{ rel, path, from, to string }

// infoMsg only sets the footer.
type infoMsg doneMsg

type blocksMsg struct {
	gen   int
	panes map[string]string
}

// checkoutMsg carries a picked checkout whose origin matched; Update saves it, then runs next.
type checkoutMsg struct {
	project, dir string
	next         next
}

// argsMsg asks for extra args for agent ag once preflight has passed.
type argsMsg struct {
	p        plan.Plan
	checkout string
	ag       config.Agent
	bg       bool
}

type startMsg struct{ t launch.Target }

// autoMsg reports an auto-run attempt; an empty p means nothing was started or tried.
type autoMsg struct {
	p   plan.Plan
	err error
}

// stepsMsg opens the finish checklist.
type stepsMsg struct {
	p     plan.Plan
	steps []launch.Step
}

// stepMsg reports one finished close step of checklist c.
type stepMsg struct {
	c   *closing
	err error
}

// handMsg reports a finished handover; it is a doneMsg that also clears the in-flight mark.
type handMsg struct {
	label string
	done  doneMsg
}

// closing is the finish checklist: steps[:next] ran, err is steps[next]'s failure.
type closing struct {
	p     plan.Plan
	steps []launch.Step
	next  int
	err   error
	busy  bool
}

type tailMsg struct {
	gen    int
	id     string
	text   string
	failed bool // the pane is gone or rex failed: stop polling
}

// next continues a launch once the plan's checkout is known.
type next func(m *Model, checkout string) tea.Cmd

// ctxStamp is a transcript as last read.
type ctxStamp struct {
	path  string
	mtime time.Time
	n     int
}

// ctxMsg carries context sizes by plan label; a label missing from it has no known size now.
type ctxMsg struct {
	tokens map[string]int
	seen   map[string]ctxStamp
}

type item struct {
	p         plan.Plan
	states    map[string]ghpr.PR
	panes     map[string]string
	status    map[string]string // every loaded plan's status by project/slug
	ended     map[string]string
	byProject bool           // grouped by project, see item.group
	tokens    map[string]int // context size of the agent in a plan's pane, by project/slug
	limit     int            // tokens at which the size turns yellow; 0 is off
}

// inputs is what tag.Need reads beyond the plan itself.
func (m *Model) inputs() tag.Inputs {
	return tag.Inputs{States: m.states, Status: m.status, Ended: m.ended, Tokens: m.tokens, Limit: m.cfg.HandoverTokens}
}

// ctxRefresh reads the context size of each plan with an open pane and an existing worktree.
// The transcript is read again only when its file or mtime changed.
func (m *Model) ctxRefresh() tea.Cmd {
	if m.cfg.HandoverTokens == 0 {
		return nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	type job struct {
		label, dir string
		after      time.Time
	}
	var jobs []job
	for _, p := range m.plans {
		co := m.cfg.Projects[p.Project]
		// only Claude writes transcripts: under another agent the newest one is an old session's
		if _, agent, ok := launch.PaneOf(m.panes, p); !ok || agent != config.Claude || co == "" {
			continue
		}
		if dir := launch.Worktree(co, p.Slug); dirExists(dir) {
			jobs = append(jobs, job{p.Label(), dir, m.ctxAfter[p.Label()]})
		}
	}
	prev := maps.Clone(m.ctxSeen) // the Cmd runs off the Update goroutine
	return func() tea.Msg {
		out, seen := map[string]int{}, map[string]ctxStamp{}
		for _, j := range jobs {
			path, mt := transcript.Latest(home, j.dir)
			if path == "" || mt.Before(j.after) {
				continue
			}
			st := prev[j.dir]
			if st.path != path || !st.mtime.Equal(mt) {
				n, err := transcript.Read(path)
				if err != nil {
					continue
				}
				st = ctxStamp{path, mt, n}
			}
			seen[j.dir], out[j.label] = st, st.n
		}
		return ctxMsg{out, seen}
	}
}

func dirExists(dir string) bool {
	fi, err := os.Stat(dir)
	return err == nil && fi.IsDir()
}

// need is the plan's tag, see tag.Need.
func (i item) need() string {
	return tag.Need(i.p, tag.Inputs{States: i.states, Status: i.status, Ended: i.ended, Tokens: i.tokens, Limit: i.limit})
}

// FilterValue starts with the title: the row highlights matches by rune index into it.
func (i item) FilterValue() string { return i.p.Title + " " + i.p.Rel + " " + i.p.Status }

type Model struct {
	root      string
	cfg       *config.Config
	r         run.Runner
	list      list.Model
	pal       *palette    // nil until the terminal reports its background
	light     bool        // the terminal reported a light background
	md        *mdCache    // the last Glamour render, see renderMarkdown; a pointer so View keeps it
	plans     []plan.Plan // the last loaded list, unsorted
	status    map[string]string
	states    map[string]ghpr.PR
	seen      map[string]time.Time // PR key -> time of its last good answer
	kept      map[string]bool      // PR keys showing their last good state after a failed fetch
	ctxAfter  map[string]time.Time // plan label -> when its handover finished: older transcripts are the old session's
	ctxLoaded bool                 // the first ctxMsg has arrived; until then no size is known, which is not "no hand over"
	tokens    map[string]int       // plan label -> context size of its pane's agent, see ctxRefresh
	ctxSeen   map[string]ctxStamp  // worktree -> the transcript read last, so an unchanged one is not read again
	prErr     map[string]string    // PR key -> why its last fetch failed; cleared on a good answer
	panes     map[string]string    // pane ids by label, from the last load
	live      map[string]string    // plan pane label -> the plan's LastLog when the pane was first seen
	ended     map[string]string    // plan pane label -> LastLog when its pane went away; in memory only
	all       bool
	byProject bool   // the list is grouped by project, toggled with o; never saved
	gen       int    // bumped on every load so late answers from an old load are dropped
	sgen      int    // bumped on R so late gh answers are dropped
	stamp     string // plan.Stamp of the files as last seen

	detail *viewport.Model // non-nil while the detail view is open
	cur    plan.Plan
	tail   string // capture of cur's pane, shown in the detail view
	tailG  int    // bumped when the detail view closes so a running tail loop stops
	tailOn bool   // a tail loop is running for the open detail view

	closing *closing          // non-nil while the finish checklist is open
	handing map[string]bool   // pane labels with a handover waiting for its Log line
	tags    map[string]string // plan Rel -> last need tag, see notify
	waiting map[string]bool   // plan Rel -> ready and blocked at the last notify

	prMissing map[string]bool // plan Rel -> a PR was unfetched or unknown at the last notify

	width     int // the terminal's, from the last WindowSizeMsg
	height    int
	top       int                    // the list's first body line on screen
	noPreview bool                   // the user hid the preview beside the list
	rs        list.DefaultItemStyles // row colours, per theme
	retro     bool                   // the monthly retro is due: it is the 1st
	help      *viewport.Model        // non-nil while the help screen is open
	footer    string                 // under the list, wrapped to its width: result or error
	confirm   string                 // status the popup asks y for, for cur; "" when not confirming
	undo      *undo                  // what z undoes, nil when nothing; in memory only
	quitArmed bool                   // the quit popup is open: q while a handover waits
	form      *huh.Form              // non-nil while a form is open
	title     string                 // the open form's heading
	submit    func(m *Model) tea.Cmd
	formFit   func(m Model) // refits the open form's fields to the window, nil when they need none

	StaleSkills bool   // set by main at startup: a skill underway's actions call is not installed
	Version     string // set by main at startup, shown in the header

	agent string // agent for new-pane actions, switched with tab; never saved

	autoBusy bool            // an auto-run start is in flight
	autoSkip map[string]bool // plan Rel -> started, or its auto-run check failed; skipped until restart
}

func New(cfg *config.Config, r run.Runner) Model {
	l := list.New(nil, listDelegate(), 0, 0)
	// underway draws the header, rows and footer itself; the list model keeps items, selection, filter and keys.
	l.SetShowTitle(false)
	l.SetShowStatusBar(false)
	l.SetShowPagination(false)
	l.SetShowHelp(false)
	l.SetShowFilter(false)
	l.FilterInput.Prompt = "/ "
	l.KeyMap.NextPage.SetKeys("right", "l", "pgdown", "f") // "d" is set done
	l.KeyMap.PrevPage.SetKeys("left", "pgup")              // "h" is handover, "u" set draft, "b" opens a PR
	l.KeyMap.GoToStart.SetKeys("home")                     // g and G run plans
	l.KeyMap.GoToEnd.SetKeys("end")
	l.KeyMap.NextPage.SetHelp("→/pgdn", "page down")
	l.KeyMap.PrevPage.SetHelp("←/pgup", "page up")
	l.KeyMap.GoToStart.SetHelp("home", "first")
	l.KeyMap.GoToEnd.SetHelp("end", "last")
	l.KeyMap.Quit.SetKeys("q") // esc leaves the detail view; a second esc must not quit
	root := cfg.Root()
	// The stamp is taken before the first load, so a write between the two still reloads.
	return Model{root: root, cfg: cfg, r: r, list: l, states: map[string]ghpr.PR{}, seen: map[string]time.Time{}, kept: map[string]bool{}, prErr: map[string]string{}, tokens: map[string]int{}, ctxSeen: map[string]ctxStamp{}, ctxAfter: map[string]time.Time{}, panes: map[string]string{}, live: map[string]string{}, ended: map[string]string{}, handing: map[string]bool{}, tags: map[string]string{}, waiting: map[string]bool{}, prMissing: map[string]bool{}, autoSkip: map[string]bool{}, stamp: plan.Stamp(root),
		agent: config.Claude, rs: dragon.itemStyles(true), md: &mdCache{}, retro: time.Now().Day() == 1}
}

func (m Model) Init() tea.Cmd {
	// Mode 2031 makes the terminal report OS light/dark switches; main turns it off on exit.
	return tea.Batch(m.load(), tea.RequestBackgroundColor, tea.Raw(ansi.SetModeLightDark), m.watch(), prTicker())
}

func (m Model) watch() tea.Cmd {
	root := m.root
	return tea.Tick(reloadTick, func(time.Time) tea.Msg { return stampMsg{plan.Stamp(root)} })
}

func prTicker() tea.Cmd { return tea.Tick(prTick, func(time.Time) tea.Msg { return prTickMsg{} }) }

func (m Model) load() tea.Cmd {
	root, all, gen := m.root, m.all, m.gen
	return func() tea.Msg {
		ps, err := plan.List(root, "*", true)
		status := map[string]string{}
		for _, p := range ps {
			status[p.Label()] = p.Status
		}
		if !all {
			ps = slices.DeleteFunc(ps, plan.Plan.Hidden)
		}
		return plansMsg{gen, ps, status, err}
	}
}

// autoRun starts the next ready, unblocked plan under claude in a pane, see launch.Next;
// nil when auto-run is off, outside Rex and tmux, or while a start is in flight.
func (m *Model) autoRun() tea.Cmd {
	if m.cfg.AutoRun == 0 || m.autoBusy || !panes.Available() {
		return nil
	}
	m.autoBusy = true
	// copies: the Cmd runs off the Update goroutine
	root, r, limit, ag := m.root, m.r, m.cfg.AutoRun, m.cfg.Agents[config.Claude]
	cos, skip := maps.Clone(m.cfg.Projects), maps.Clone(m.autoSkip)
	return func() tea.Msg {
		ctx := context.Background()
		all, err := plan.List(root, "*", true) // done blockers must be visible
		if err != nil {
			return autoMsg{err: err}
		}
		ids, err := panes.Blocks(ctx, r)
		if err != nil {
			return autoMsg{} // quiet, like the pane poll
		}
		p, co, ok := launch.Next(all, ids, cos, limit, skip)
		if !ok {
			return autoMsg{}
		}
		if err := launch.Check(ctx, r, root, p, co); err != nil {
			return autoMsg{p, err}
		}
		_, err = launch.Start(ctx, r, launch.Run(p, co, ag, false, nil))
		return autoMsg{p, err}
	}
}

// blocks reads the panes; quiet drops errors, for the poll that would otherwise repeat them every tick.
func (m Model) blocks(gen int, quiet bool) tea.Cmd {
	if !panes.Available() {
		return nil
	}
	r := m.r
	return func() tea.Msg {
		ids, err := panes.Blocks(context.Background(), r)
		if err != nil {
			if quiet {
				return nil
			}
			return infoMsg{err: err}
		}
		return blocksMsg{gen, ids}
	}
}

// capture reads id's screen after wait; the reply keeps the loop going while the detail view is open.
func (m Model) capture(gen int, id string, wait time.Duration) tea.Cmd {
	r := m.r
	return tea.Tick(wait, func(time.Time) tea.Msg {
		out, err := panes.Capture(context.Background(), r, id)
		if err != nil {
			out = "capture failed: " + err.Error()
		}
		return tailMsg{gen, id, out, err != nil}
	})
}

// refetch fetches every PR of the loaded plans once when all, else those that can still change or were kept.
func (m Model) refetch(all bool) tea.Cmd {
	var cmds []tea.Cmd
	done := map[string]bool{}
	for _, p := range m.plans {
		for _, pr := range p.PRs {
			k := ghpr.Key(p.Repo, pr)
			if s := m.states[k].State; !done[k] && (all || s == "OPEN" || s == "CLOSED" || s == ghpr.Unknown || m.kept[k]) { // only MERGED is final: a closed PR can be reopened
				done[k] = true
				cmds = append(cmds, m.fetch(m.sgen, p.Repo, pr))
			}
		}
	}
	return tea.Batch(cmds...)
}

func (m Model) fetch(gen int, repo, pr string) tea.Cmd {
	return func() tea.Msg {
		return stateMsg{gen, ghpr.Key(repo, pr), ghpr.Fetch(context.Background(), m.r, repo, pr)}
	}
}

// debrief notes plan panes that appeared or went away. One that went away while its plan's
// last Log line was the same as when it appeared goes into m.ended: the agent left no Log line.
func (m *Model) debrief(ids map[string]string) {
	for _, p := range m.plans {
		l := p.Label()
		if _, _, on := launch.PaneOf(ids, p); on {
			if _, seen := m.live[l]; !seen {
				m.live[l] = p.LastLog()
				delete(m.ended, l)
			}
			continue
		}
		if last, seen := m.live[l]; seen {
			if (p.Status == "ready" || p.Status == "active") && p.LastLog() == last {
				m.ended[l] = last
			}
			delete(m.live, l)
		}
	}
	for l := range m.live { // its plan is no longer loaded
		project, slug, _ := strings.Cut(l, "/")
		if _, _, on := launch.PaneOf(ids, plan.Plan{Project: project, Slug: slug}); !on {
			delete(m.live, l)
		}
	}
}

// alertTags are the needs worth a notification; "run" is your own doing and "fix front matter" is visible at once.
var alertTags = map[string]bool{"agent asks": true, "ci failed": true, "changes requested": true, "hand over": true, "no log line": true, "finish": true}

// prTags are the alert tags read from PR states.
var prTags = map[string]bool{"ci failed": true, "changes requested": true, "finish": true}

// notify sends one OSC 9 per plan whose tag changed into an alert tag. A plan's first tag is
// a silent baseline. So is a PR tag right after a PR was unfetched or unknown, or the first
// fetch after startup would alert every failing plan; the other tags don't wait for gh.
func (m *Model) notify() tea.Cmd {
	var cmds []tea.Cmd
	for _, p := range m.plans {
		missing := slices.ContainsFunc(p.PRs, func(pr string) bool {
			s := m.states[ghpr.Key(p.Repo, pr)].State
			return s == pending || s == ghpr.Unknown
		})
		need := tag.Need(p, m.inputs())
		silent := prTags[need] && (missing || m.prMissing[p.Rel])
		m.prMissing[p.Rel] = missing
		if old, seen := m.tags[p.Rel]; seen && need != old && alertTags[need] && !silent {
			cmds = append(cmds, tea.Raw(ansi.Notify("underway: "+p.Project+"/"+p.Slug+": "+need)))
		}
		m.tags[p.Rel] = need
		if need == "run" && m.waiting[p.Rel] {
			cmds = append(cmds, tea.Raw(ansi.Notify("underway: "+p.Project+"/"+p.Slug+": unblocked, ready to run")))
		}
		m.waiting[p.Rel] = p.Status == "ready" && len(tag.Blockers(p, m.status)) > 0
	}
	return tea.Batch(cmds...)
}

// setRows reorders the list, after checking every plan for a new need: a tag can change without the order changing.
func (m *Model) setRows(force bool) tea.Cmd {
	return tea.Batch(m.notify(), m.reorder(force))
}

// reorder ranks the loaded plans into the list, keeping the cursor on the same plan.
// While a filter is active the order is kept: rows moving under the cursor while you
// type a filter would be worse than a stale order. Forced, it still updates the rows'
// contents in place then; unforced, it does nothing then or when the order is unchanged.
func (m *Model) reorder(force bool) tea.Cmd {
	rows := rank(m.plans, m.inputs(), m.byProject)
	cur := m.list.Items()
	if m.list.FilterState() != list.Unfiltered {
		if !force {
			return nil
		}
		byRel := make(map[string]plan.Plan, len(rows))
		for _, p := range rows {
			byRel[p.Rel] = p
		}
		same := len(cur) == len(rows)
		for i := 0; same && i < len(cur); i++ {
			_, same = byRel[cur[i].(item).p.Rel]
		}
		if same { // SetItems would blank the filtered rows until the new matches arrive
			var cmd tea.Cmd
			for i, it := range cur {
				cmd = m.list.SetItem(i, item{byRel[it.(item).p.Rel], m.states, m.panes, m.status, m.ended, m.byProject, m.tokens, m.cfg.HandoverTokens}) // the last filter cmd sees every update
			}
			m.fit() // statuses may have changed under the filter
			return cmd
		}
	} else if !force && slices.EqualFunc(cur, rows, func(i list.Item, p plan.Plan) bool { return i.(item).p.Rel == p.Rel }) {
		return nil
	}
	sel, _ := m.list.SelectedItem().(item)
	items := make([]list.Item, len(rows))
	idx := -1
	for i, p := range rows {
		items[i] = item{p, m.states, m.panes, m.status, m.ended, m.byProject, m.tokens, m.cfg.HandoverTokens}
		if sel.p.Rel != "" && p.Rel == sel.p.Rel {
			idx = i
		}
	}
	cmd := m.list.SetItems(items)
	m.fit()
	if idx >= 0 && m.list.FilterState() == list.Unfiltered {
		m.list.Select(idx)
	}
	return cmd
}

// fit sizes the list to the terminal less the header and the footer line; listBody draws the box lines.
func (m *Model) fit() {
	if m.height == 0 {
		return
	}
	m.list.SetSize(m.contentWidth(), max(1, m.height-2))
}

// Update runs update, then keeps the selected row on screen.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	tm, cmd := m.update(msg)
	mm := tm.(Model)
	mm.keepVisible()
	return mm, cmd
}

func (m Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.fit()
		m.renderHelp()
		if m.detail != nil {
			m.detail.SetWidth(m.contentWidth())
			m.detail.SetHeight(max(1, m.height-2))
			m.renderDetail()
		}
		cmd := m.sizeForm()
		return m, cmd

	// Theme reports carry the flag, so no background query round trip is needed.
	case uv.DarkColorSchemeEvent:
		m.applyTheme(true)
		return m, nil
	case uv.LightColorSchemeEvent:
		m.applyTheme(false)
		return m, nil
	case tea.BackgroundColorMsg:
		m.applyTheme(msg.IsDark())
		return m, nil

	case plansMsg:
		if msg.gen != m.gen {
			return m, nil
		}
		if msg.err != nil {
			m.footer = "error: " + msg.err.Error()
			return m, nil
		}
		// states are kept across reloads: an agent writing its plan every few seconds must not cost gh calls.
		m.panes, m.status = map[string]string{}, map[string]string{}
		m.plans = msg.plans
		maps.Copy(m.status, msg.status)
		cmds := []tea.Cmd{m.blocks(m.gen, false)}
		for _, p := range msg.plans {
			m.status[p.Project+"/"+p.Slug] = p.Status
			for _, pr := range p.PRs {
				k := ghpr.Key(p.Repo, pr)
				if _, ok := m.states[k]; !ok {
					m.states[k] = ghpr.PR{State: pending}
					cmds = append(cmds, m.fetch(m.sgen, p.Repo, pr))
				}
			}
			if (m.detail != nil || m.confirm != "") && p.Rel == m.cur.Rel { // a deleted file keeps the old copy
				m.cur = p
			}
		}
		if (m.detail != nil || m.confirm != "") && !m.all && !slices.ContainsFunc(msg.plans, func(p plan.Plan) bool { return p.Rel == m.cur.Rel }) {
			if p, err := plan.Load(m.root, m.cur.Path); err == nil { // set done or dropped under the detail view or a confirm: not in the list now
				m.cur = p
			}
		}
		m.renderDetail()
		cmds = append(cmds, m.setRows(true))
		return m, tea.Batch(cmds...)

	case stampMsg:
		cmds := []tea.Cmd{m.watch(), m.setRows(false)} // catches up the order held while a filter was on
		if msg.s != m.stamp {
			m.stamp = msg.s
			m.gen++
			cmds = append(cmds, m.load())
		} else {
			cmds = append(cmds, m.blocks(m.gen, true)) // a pane can close with no plan change
		}
		cmds = append(cmds, m.autoRun(), m.ctxRefresh())
		return m, tea.Batch(cmds...)

	case ctxMsg:
		m.ctxSeen = msg.seen
		first := !m.ctxLoaded
		m.ctxLoaded = true
		if !first && maps.Equal(m.tokens, msg.tokens) {
			return m, nil
		}
		m.tokens = msg.tokens
		if first { // the sizes read at startup are a silent baseline, like PR states
			for _, p := range m.plans {
				if _, seen := m.tags[p.Rel]; seen {
					m.tags[p.Rel] = tag.Need(p, m.inputs())
				}
			}
		}
		m.renderDetail()
		return m, m.setRows(true)

	case autoMsg:
		m.autoBusy = false
		label := msg.p.Project + "/" + msg.p.Slug
		if msg.p.Rel == "" {
			if msg.err != nil {
				m.footer = "error: " + msg.err.Error()
			}
			return m, nil
		}
		// a started plan is skipped too: a pane closed before claude made the worktree must not restart every tick
		m.autoSkip[msg.p.Rel] = true
		if msg.err != nil {
			m.footer = "auto-run skipped " + label + ": " + msg.err.Error()
			return m, nil
		}
		m.footer = "auto-started " + label
		m.gen++
		return m, tea.Batch(m.load(), tea.Raw(ansi.Notify("underway: "+label+": auto-started")))

	case prTickMsg:
		return m, tea.Batch(prTicker(), m.refetch(false))

	case doneMsg:
		m.footer = msg.info
		if msg.err != nil {
			m.footer = "error: " + msg.err.Error()
		}
		m.gen++
		return m, m.load()

	case infoMsg:
		m.footer = msg.info
		if msg.err != nil {
			m.footer = "error: " + msg.err.Error()
		}
		return m, nil

	case blocksMsg:
		if msg.gen == m.gen {
			m.debrief(msg.panes)
			// refill, not replace: the list items share this map
			clear(m.panes)
			maps.Copy(m.panes, msg.panes)
			cmd := m.setRows(false)                                                             // rows read the shared maps; this only reorders
			if id, _, ok := launch.PaneOf(m.panes, m.cur); ok && m.detail != nil && !m.tailOn { // pane started after the detail opened
				m.tailOn = true
				return m, tea.Batch(cmd, m.capture(m.tailG, id, 0))
			}
			return m, cmd
		}
		return m, nil

	case checkoutMsg:
		if err := m.cfg.SaveProject(msg.project, msg.dir); err != nil {
			m.footer = "error: " + err.Error()
			return m, nil
		}
		cmd := msg.next(&m, msg.dir)
		return m, cmd

	case argsMsg:
		cmd := m.askArgs(msg)
		return m, cmd

	case startMsg:
		t, r := msg.t, m.r
		if t.Bg || panes.Available() {
			return m, func() tea.Msg {
				out, err := launch.Start(context.Background(), r, t)
				info := "started " + t.Label
				if out != "" {
					info += ": " + out
				}
				return doneMsg{info, err}
			}
		}
		c := exec.Command(t.Argv[0], t.Argv[1:]...) // no pane backend: the agent takes the terminal until it exits
		c.Dir = t.Dir
		return m, tea.ExecProcess(c, func(err error) tea.Msg { return doneMsg{"exited (" + t.Label + ")", err} })

	case stepsMsg:
		if m.closing != nil { // c pressed twice: the open checklist may have a step running
			return m, nil
		}
		if len(msg.steps) == 0 {
			m.footer = msg.p.Slug + ": nothing left to clean up"
			return m, nil
		}
		m.closing = &closing{p: msg.p, steps: msg.steps}
		m.confirm, m.quitArmed = "", false
		return m, nil

	case handMsg:
		delete(m.handing, msg.label)
		if msg.done.err == nil { // the old session's transcript is the newest until the new one writes
			m.ctxAfter[msg.label] = time.Now()
			delete(m.tokens, msg.label)
		}
		return m.Update(msg.done)

	case statusMsg:
		m.undo = msg.undo
		return m.Update(msg.done)

	case stepMsg:
		c := msg.c
		if c == nil || c != m.closing {
			return m, nil
		}
		c.busy = false
		if c.err = msg.err; c.err == nil {
			c.next++
		}
		if c.next == len(c.steps) {
			m.closing = nil
			m.footer = "finished " + c.p.Slug
			m.gen++
			return m, m.load()
		}
		return m, nil

	case tailMsg:
		if msg.gen != m.tailG || m.detail == nil {
			return m, nil
		}
		m.tail = msg.text
		m.renderDetail()
		if msg.failed {
			m.tailOn = false
			return m, nil
		}
		return m, m.capture(msg.gen, msg.id, tailTick)

	case stateMsg:
		if msg.gen == m.sgen {
			old := m.states[msg.key].State
			switch {
			case msg.pr.State != ghpr.Unknown:
				m.states[msg.key], m.seen[msg.key] = msg.pr, time.Now()
				delete(m.kept, msg.key)
				delete(m.prErr, msg.key)
			case old == "" || old == pending || old == ghpr.Unknown:
				m.states[msg.key] = msg.pr
			default: // a gh failure must not wipe a known state, see prStatus
				m.kept[msg.key] = true
			}
			if msg.pr.State == ghpr.Unknown {
				m.prErr[msg.key] = msg.pr.Err
			}
			m.renderDetail()
			return m, m.setRows(false)
		}
		return m, nil

	case tea.MouseWheelMsg:
		switch {
		case m.prompting(), m.list.SettingFilter():
		case m.help != nil:
			vp, cmd := m.help.Update(msg)
			m.help = &vp
			return m, cmd
		case m.detail != nil:
			vp, cmd := m.detail.Update(msg)
			m.detail = &vp
			return m, cmd
		case msg.Button == tea.MouseWheelUp:
			m.list.CursorUp()
		case msg.Button == tea.MouseWheelDown:
			m.list.CursorDown()
		}
		return m, nil

	case tea.MouseClickMsg:
		if msg.Button != tea.MouseLeft || m.prompting() || m.help != nil || m.detail != nil || m.list.SettingFilter() {
			return m, nil
		}
		i := m.rowAt(msg.X, msg.Y)
		if i < 0 {
			return m, nil
		}
		m.footer = ""
		if i == m.list.Index() { // a click on the selected row opens it, like enter
			it, _ := m.list.SelectedItem().(item)
			cmd := m.openDetail(it.p)
			return m, cmd
		}
		m.list.Select(i)
		return m, nil

	case tea.KeyPressMsg:
		if m.form != nil {
			return m.updateForm(msg)
		}
		if m.closing != nil {
			return m.updateClose(msg)
		}
		if m.confirm != "" {
			st, p := m.confirm, m.cur
			m.confirm = ""
			if msg.String() == "ctrl+c" {
				return m, tea.Quit
			}
			if msg.String() != "y" {
				return m, nil
			}
			m.undo = nil
			return m, setStatusCmd(m.root, p, st)
		}
		if m.quitArmed {
			m.quitArmed = false
			if msg.String() == "ctrl+c" || key.Matches(msg, m.list.KeyMap.Quit) {
				return m, tea.Quit
			}
			return m, nil
		}
		if m.help != nil {
			return m.updateHelp(msg)
		}
		if m.detail != nil {
			return m.updateDetail(msg)
		}
		if m.list.SettingFilter() {
			break
		}
		m.footer = ""
		if key.Matches(msg, keyHelp) {
			m.openHelp()
			return m, nil
		}
		it, sel := m.list.SelectedItem().(item)
		switch {
		case key.Matches(msg, m.list.KeyMap.Quit) && len(m.handing) > 0:
			m.quitArmed = true
			return m, nil
		case key.Matches(msg, keyAgent):
			m.switchAgent()
			return m, nil
		case key.Matches(msg, keyUndo): // not in planKey: the change may have emptied the list
			cmd := m.undoStatus()
			return m, cmd
		case key.Matches(msg, keyNew):
			cmd := m.newPlanForm(it.p.Project) // own statement: it mutates m before m is returned
			return m, cmd
		case key.Matches(msg, keyOpen):
			if !sel {
				return m, nil
			}
			cmd := m.openDetail(it.p)
			return m, cmd
		case key.Matches(msg, keyGroupBy):
			m.byProject = !m.byProject
			cmd := m.reorder(true)
			return m, cmd
		case key.Matches(msg, keyRefresh):
			m.sgen++
			m.gen++
			return m, tea.Batch(m.load(), m.refetch(true))
		case key.Matches(msg, keyPreview):
			m.noPreview = !m.noPreview
			return m, nil
		case key.Matches(msg, keyAll):
			m.all = !m.all
			m.gen++
			return m, m.load()
		}
		if sel {
			if cmd, ok := m.planKey(msg, it.p); ok {
				return m, cmd
			}
		}
	}
	if m.form != nil {
		return m.updateForm(msg)
	}
	var cmd tea.Cmd
	was := m.list.FilterState()
	m.list, cmd = m.list.Update(msg)
	if was != list.Unfiltered && m.list.FilterState() == list.Unfiltered { // catch up the order held while filtering
		cmd = tea.Batch(cmd, m.reorder(false))
	}
	return m, cmd
}

// planKey handles the keys that act on plan p, in the list and the detail view; false when k is none of them.
func (m *Model) planKey(msg tea.KeyPressMsg, p plan.Plan) (tea.Cmd, bool) {
	switch {
	case m.agent != config.Claude && key.Matches(msg, keyBg):
		m.footer = "G runs claude only · tab switches back to claude"
		return nil, true
	case key.Matches(msg, keyRun, keyBg):
		bg, r, root, ag := msg.String() == "G", m.r, m.root, m.cfg.Agents[m.agent]
		cmd := m.withCheckout(p, func(_ *Model, co string) tea.Cmd {
			return func() tea.Msg {
				if err := launch.Check(context.Background(), r, root, p, co); err != nil {
					return infoMsg{err: err}
				}
				return argsMsg{p, co, ag, bg}
			}
		})
		return cmd, true
	case key.Matches(msg, keyFocus):
		id, _, ok := launch.PaneOf(m.panes, p)
		if !ok {
			m.footer = "no pane labelled " + p.Label()
			return nil, true
		}
		r := m.r
		return func() tea.Msg { return infoMsg{err: panes.Focus(context.Background(), r, id)} }, true
	case key.Matches(msg, keyClose):
		r, merged := m.r, tag.Landed(p, m.states)
		cmd := m.withCheckout(p, func(m *Model, co string) tea.Cmd {
			panes := maps.Clone(m.panes) // the Cmd runs off the Update goroutine
			return func() tea.Msg {
				steps, err := launch.CloseSteps(context.Background(), r, p, co, panes, merged)
				if err != nil {
					return infoMsg{err: err}
				}
				return stepsMsg{p, steps}
			}
		})
		return cmd, true
	case key.Matches(msg, keyHand):
		r, agents := m.r, m.cfg.Agents
		if m.handing[p.Label()] {
			m.footer = "handover of " + p.Slug + " is already waiting for its Log line"
			return nil, true
		}
		cmd := m.withCheckout(p, func(m *Model, co string) tea.Cmd {
			m.handing[p.Label()] = true
			return tea.Batch(
				func() tea.Msg { return infoMsg{info: "handover: waiting for " + p.Slug + " to write its Log line"} },
				func() tea.Msg {
					ctx, cancel := context.WithTimeout(context.Background(), handoverWait)
					defer cancel()
					return handMsg{p.Label(), doneMsg{"handed " + p.Slug + " over to a fresh pane", launch.Handover(ctx, r, p, co, agents, tailTick)}}
				})
		})
		return cmd, true
	case key.Matches(msg, keyAnswer):
		return m.answerForm(p), true
	case key.Matches(msg, keyBrowse):
		return m.openPR(p), true
	case key.Matches(msg, keyEdit):
		return editor(p.Path), true
	case key.Matches(msg, keyReady, keyDone, keyDrop, keyDraft):
		st := setStatus[msg.String()]
		if p.Status == st {
			m.footer = p.Rel + " is already " + st
			return nil, true
		}
		m.confirm, m.cur = st, p
		return nil, true
	}
	if a, ok := m.action(msg.String()); ok {
		return m.runAction(a, p), true
	}
	return nil, false
}

// setStatusCmd sets p to st. The undo keeps the status the file had just before, which may
// differ from p's; a plan with invalid front matter had none to go back to.
func setStatusCmd(root string, p plan.Plan, st string) tea.Cmd {
	return func() tea.Msg {
		was, err := plan.Load(root, p.Path)
		if err == nil {
			err = plan.SetStatus(p.Path, st)
		}
		msg := statusMsg{done: doneMsg{p.Rel + " set to " + st, err}}
		if err == nil && was.Status != plan.Invalid && was.Status != st {
			msg.undo = &undo{p.Rel, p.Path, was.Status, st}
			msg.done.info += " · z undo"
		}
		return msg
	}
}

// undoStatus takes back the last status change, unless the plan's status changed again since.
func (m *Model) undoStatus() tea.Cmd {
	u, root := m.undo, m.root
	if u == nil {
		m.footer = "nothing to undo"
		return nil
	}
	m.undo = nil
	return func() tea.Msg {
		now, err := plan.Load(root, u.path)
		if err != nil {
			return doneMsg{err: err}
		}
		if now.Status != u.to {
			return doneMsg{info: u.rel + " is " + now.Status + " now, not " + u.to + ": not undone"}
		}
		return doneMsg{u.rel + " set back to " + u.from, plan.SetStatus(u.path, u.from)}
	}
}

func (m *Model) openForm(title string, submit func(m *Model) tea.Cmd, fields ...huh.Field) tea.Cmd {
	m.title, m.submit, m.formFit = title, submit, nil
	m.confirm, m.quitArmed = "", false // one prompt at a time
	m.form = huh.NewForm(huh.NewGroup(fields...)).WithShowHelp(true)
	if m.pal != nil {
		m.form = m.form.WithTheme(huh.ThemeFunc(m.pal.form))
	}
	init := m.form.Init()
	return tea.Batch(init, m.sizeForm())
}

func (m *Model) newPlanForm(project string) tea.Cmd {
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
	var slug, title, why string
	root := m.root
	submit := func(m *Model) tea.Cmd {
		root, r := m.root, m.r
		pr := strings.TrimSpace(project)
		co := m.cfg.Projects[pr] // read here: the map is only touched on the Update goroutine
		return func() tea.Msg {
			f, err := plan.Create(root, pr, slug, strings.TrimSpace(title), why, repoOf(r, co, root, pr), time.Now())
			return doneMsg{"created " + f, err}
		}
	}
	return m.openForm("New plan", submit,
		huh.NewInput().Title("Project").Suggestions(projects).Value(&project).Validate(notEmpty),
		huh.NewInput().Title("Slug").Value(&slug).Validate(func(s string) error { return slugErr(root, project, s) }),
		huh.NewInput().Title("Title").Value(&title),
		huh.NewText().Title("Idea (optional)").Lines(4).Value(&why),
	)
}

// slugErr checks the slug in the form, so a taken one keeps the form open; plan.Create still refuses to overwrite.
func slugErr(root, project, slug string) error {
	if !plan.SlugRE.MatchString(slug) {
		return fmt.Errorf("a-z 0-9 -, starting with a letter or digit")
	}
	project = strings.TrimSpace(project)
	if _, err := os.Stat(filepath.Join(root, project, slug+".md")); err == nil {
		return fmt.Errorf("%s/%s exists (esc, then e edits it)", project, slug)
	}
	return nil
}

// withCheckout runs fn with p's checkout, first asking for the folder when the project has none.
func (m *Model) withCheckout(p plan.Plan, fn next) tea.Cmd {
	co := m.cfg.Projects[p.Project]
	if _, err := os.Stat(co); co != "" && err == nil {
		return fn(m, co)
	}
	// a saved checkout that is gone (moved or deleted) is asked for again, like a missing one
	home, _ := os.UserHomeDir()
	var dir string
	r := m.r
	return m.openForm("Checkout for "+p.Project+" ("+p.Repo+")", func(*Model) tea.Cmd {
		return func() tea.Msg {
			ctx := context.Background()
			if !gitx.IsMainCheckout(ctx, r, dir) {
				return infoMsg{err: fmt.Errorf("%s is not the top of a main checkout (not a subfolder or linked worktree)", dir)}
			}
			// A plan without repo (new project) takes any GitHub origin.
			if o := gitx.Origin(ctx, r, dir); o == "" || (p.Repo != "" && o != p.Repo) {
				return infoMsg{err: fmt.Errorf("%s: origin is %q, plan repo is %q", dir, o, p.Repo)}
			}
			return checkoutMsg{p.Project, dir, fn}
		}
	}, huh.NewFilePicker().Title("Pick the main checkout (enter selects a folder)").
		DirAllowed(true).FileAllowed(false).CurrentDirectory(home).Picking(true).Height(15).Value(&dir))
}

func (m *Model) askArgs(a argsMsg) tea.Cmd {
	var extra string
	how := "in a pane"
	if a.bg {
		how = "in the background"
	}
	if a.ag.Name != config.Claude {
		how += " under " + a.ag.Name
	}
	in := huh.NewInput().Title("Extra " + a.ag.Name + " args (enter for none)").Value(&extra)
	if a.ag.Name == config.Claude {
		in.Placeholder("e.g. --model sonnet")
	}
	r, root := m.r, m.root
	return m.openForm("Run "+a.p.Slug+" "+how, func(m *Model) tea.Cmd {
		m.autoSkip[a.p.Rel] = true // until its pane or worktree exists, auto-run would see it as free
		// shortcut: split on spaces, so a quoted value with spaces breaks; use a shell-words splitter if that is ever needed.
		args := strings.Fields(extra)
		return func() tea.Msg {
			// again: while the form was open the plan may have changed, or auto-run started it
			p, err := plan.Load(root, a.p.Path)
			if err != nil {
				return infoMsg{err: err}
			}
			if err := launch.Check(context.Background(), r, root, p, a.checkout); err != nil {
				return infoMsg{err: err}
			}
			if a.ag.Name != config.Claude {
				if err := launch.AddWorktree(context.Background(), r, a.checkout, p.Slug); err != nil {
					return infoMsg{err: err}
				}
			}
			return startMsg{launch.Run(p, a.checkout, a.ag, a.bg, args)}
		}
	}, in)
}

func (m Model) action(k string) (config.Action, bool) {
	for _, a := range m.cfg.Actions {
		if a.Key == k {
			return a, true
		}
	}
	return config.Action{}, false
}

func (m *Model) runAction(a config.Action, p plan.Plan) tea.Cmd {
	if a.Where == config.AgentPane {
		r := m.r
		return func() tea.Msg {
			err := launch.Send(context.Background(), r, a, p)
			return infoMsg{"sent " + a.Name + " to " + p.Slug, err}
		}
	}
	ag := m.cfg.Agents[m.agent]
	return m.withCheckout(p, func(_ *Model, co string) tea.Cmd {
		return func() tea.Msg {
			t, err := launch.Action(a, ag, p, co)
			if err != nil {
				return infoMsg{err: err}
			}
			return startMsg{t}
		}
	})
}

// openPR shows p's PR in the browser, asking which one when it has several.
func (m *Model) openPR(p plan.Plan) tea.Cmd {
	r := m.r
	browse := func(pr string) tea.Cmd {
		return func() tea.Msg {
			err := ghpr.Open(context.Background(), r, p.Repo, pr)
			return infoMsg{"opened " + prRef(pr), err}
		}
	}
	switch len(p.PRs) {
	case 0:
		m.footer = p.Slug + " has no PRs"
		return nil
	case 1:
		return browse(p.PRs[0])
	}
	choice := p.PRs[0]
	if i := slices.IndexFunc(p.PRs, func(pr string) bool { return m.states[ghpr.Key(p.Repo, pr)].State == "OPEN" }); i >= 0 {
		choice = p.PRs[i]
	}
	opts := make([]huh.Option[string], len(p.PRs))
	for i, pr := range p.PRs {
		opts[i] = huh.NewOption(prRef(pr)+" "+m.states[ghpr.Key(p.Repo, pr)].State, pr)
	}
	return m.openForm("Open which PR?", func(*Model) tea.Cmd { return browse(choice) },
		huh.NewSelect[string]().Options(opts...).Value(&choice))
}

// prRef is a prs entry as shown: "#n", or "owner/repo#n" as written.
func prRef(pr string) string {
	if strings.Contains(pr, "#") {
		return pr
	}
	return "#" + pr
}

// answerLines is the height of the answer's input, less in a short window.
const answerLines = 4

// answerForm asks for the answer to p's ASK. Not while a handover of p waits: the agent was
// told to stop, and its pane closes on the handover line.
func (m *Model) answerForm(p plan.Plan) tea.Cmd {
	q, ok := tag.Question(p)
	if !ok {
		m.footer = p.Slug + " asks nothing"
		return nil
	}
	waiting := "handover of " + p.Slug + " is waiting for its Log line, answer in the pane"
	if m.handing[p.Label()] {
		m.footer = waiting
		return nil
	}
	var text string
	r := m.r
	field := huh.NewText().Title(q).Lines(answerLines).Value(&text).Validate(func(s string) error {
		if strings.TrimSpace(s) == "" {
			return fmt.Errorf("required")
		}
		return nil
	})
	init := m.openForm("Answer "+p.Label(), func(m *Model) tea.Cmd {
		if m.handing[p.Label()] { // one can start while the form is open, once its checkout is verified
			m.footer = waiting
			return nil
		}
		root := m.root
		return func() tea.Msg {
			// the agent may have logged another line while the popup was open
			now, err := plan.Load(root, p.Path)
			if err != nil {
				return infoMsg{err: err}
			}
			if nq, ok := tag.Question(now); !ok || nq != q {
				return doneMsg{info: p.Slug + " asks something else now, answer not sent"}
			}
			sent, err := launch.Answer(context.Background(), r, p, text, time.Now())
			info := "answered " + p.Slug
			if !sent {
				info += " · no pane, g continues it"
			}
			return doneMsg{info, err}
		}
	}, field)
	// huh scrolls a too tall field to its title, which hides the input: the question gives way.
	m.formFit = func(m Model) {
		title, lines := q, answerLines
		if body := m.popupBodyHeight(keyHints("esc cancel")); body > 0 {
			h := max(2, body-2) // 2: huh's blank and help lines, which formBody drops when even title and input don't fit
			lines = max(1, min(answerLines, h/2))
			// the same wrap as huh's title, or the rows counted here differ from the rows drawn
			rows := strings.Split(lipgloss.Wrap(q, max(1, m.popupWidth()-2), ",.-; "), "\n") // 2: huh's left bar
			if n := max(1, h-lines); len(rows) > n {
				rows[n-1] = ansi.Truncate(strings.TrimRight(rows[n-1], " "), max(1, m.popupWidth()-3), "") + "…"
				title = strings.Join(rows[:n], "\n")
			}
		}
		field.Title(title).Lines(lines)
	}
	return tea.Batch(init, m.sizeForm())
}

// hints are the status hints for p with this model's panes, actions and agents.
func (m Model) hints(p plan.Plan) []key.Binding {
	_, _, pane := launch.PaneOf(m.panes, p)
	return hints(p, pane, len(m.leftovers(p)) > 0, m.cfg.Actions, len(m.cfg.AgentNames()))
}

// leftovers is what p still has to clean up; empty for a project with no saved checkout and no pane.
func (m Model) leftovers(p plan.Plan) []string {
	return launch.Leftovers(p, m.cfg.Projects[p.Project], m.panes)
}

// switchAgent moves to the next configured agent; the header shows it.
func (m *Model) switchAgent() {
	names := m.cfg.AgentNames()
	if len(names) == 1 {
		m.footer = "only claude is set up: add [agents.<name>] to the config"
		return
	}
	m.agent = names[(slices.Index(names, m.agent)+1)%len(names)]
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
		cmd := m.submit(&m)
		return m, cmd
	}
	return m, cmd
}

// repoOf is the project's checkout origin when known, else the repo of another plan in the project.
func repoOf(r run.Runner, checkout, root, project string) string {
	if checkout != "" {
		if o := gitx.Origin(context.Background(), r, checkout); o != "" {
			return o
		}
	}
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

// updateClose runs the checklist one confirmed step at a time and stops at the first failure.
func (m Model) updateClose(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	c := m.closing
	switch msg.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "esc", "q":
		if c.busy {
			return m, nil
		}
		m.closing = nil
		m.gen++ // earlier steps may have changed the plan
		return m, m.load()
	case "s": // skip the failed step, e.g. git branch -d on a squash-merged branch
		if c.busy || c.err == nil {
			return m, nil
		}
		c.err = nil
		return m.Update(stepMsg{c: c}) // counts as done: moves on, or finishes after the last step
	case "enter", "y", "c":
		if c.busy || (c.err != nil) != (msg.String() == "c") { // c retries a failed step, enter/y run the next one
			return m, nil
		}
		c.err = nil
		c.busy = true
		if m.undo != nil && m.undo.rel == c.p.Rel { // z would reopen a plan whose worktree is gone
			m.undo = nil
		}
		step := c.steps[c.next]
		return m, func() tea.Msg { return stepMsg{c, step.Run(context.Background())} }
	}
	return m, nil
}

// viewClose is the checklist popup's body and hint. Finished steps are left out, oldest
// first, while the body is too tall; then commands are cut to one line, so the current step's
// error stays visible.
func (m Model) viewClose() (body, hint string) {
	c := m.closing
	hint = keyHints("enter run the > step · esc leave")
	switch {
	case c.busy:
		hint = faint.Render("running…")
	case c.err != nil:
		hint = faint.Render("stopped at the failed step, nothing after it ran · ") + keyHints("c retry · s skip it · esc leave")
	}
	h := m.popupBodyHeight(hint)
	render := func(from int, oneLine bool) string {
		var lines []string
		for i := from; i < len(c.steps); i++ {
			mark := "  "
			switch {
			case i < c.next:
				mark = "✓ "
			case i == c.next && c.err != nil:
				mark = "✗ "
			case i == c.next:
				mark = "> "
			}
			cmd := mark + c.steps[i].Cmd
			if oneLine {
				cmd = ansi.Truncate(cmd, m.popupWidth(), "…")
			}
			lines = append(lines, cmd)
			if i == c.next && c.err != nil {
				lines = append(lines, "    "+c.err.Error())
			}
		}
		return m.popupWrap(strings.Join(lines, "\n"))
	}
	for from := 0; ; from++ {
		body = render(from, false)
		if h == 0 || lipgloss.Height(body) <= h {
			return body, hint
		}
		if from >= c.next {
			return render(from, true), hint
		}
	}
}

// openDetail opens the detail view of p and starts tailing its pane if it has one.
func (m *Model) openDetail(p plan.Plan) tea.Cmd {
	vp := viewport.New(viewport.WithWidth(m.contentWidth()), viewport.WithHeight(max(1, m.height-2)))
	// u, d and h are plan keys here: keep only their ctrl and arrow forms
	vp.KeyMap.HalfPageUp.SetKeys("ctrl+u")
	vp.KeyMap.HalfPageDown.SetKeys("ctrl+d")
	vp.KeyMap.Left.SetKeys("left")
	vp.KeyMap.Right.SetKeys("right")
	m.detail, m.cur, m.tail = &vp, p, ""
	m.renderDetail()
	if id, _, ok := launch.PaneOf(m.panes, p); ok {
		m.tailOn = true
		return m.capture(m.tailG, id, 0)
	}
	return nil
}

func (m Model) updateDetail(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	m.footer = ""
	switch {
	case msg.String() == "ctrl+c":
		return m, tea.Quit
	case key.Matches(msg, keyBack):
		m.detail, m.tail, m.tailOn = nil, "", false
		m.tailG++
		return m, nil
	case key.Matches(msg, keyAgent):
		m.switchAgent()
		return m, nil
	case key.Matches(msg, keyUndo):
		cmd := m.undoStatus()
		return m, cmd
	case key.Matches(msg, keyHelp):
		m.openHelp()
		return m, nil
	}
	if cmd, ok := m.planKey(msg, m.cur); ok {
		return m, cmd
	}
	vp, cmd := m.detail.Update(msg)
	m.detail = &vp
	return m, cmd
}

func (m *Model) applyTheme(dark bool) {
	p := lotus
	if dark {
		p = dragon
	}
	m.pal = &p
	setTheme(p)
	m.list.Styles = p.listStyles(dark)
	m.rs = p.itemStyles(dark)
	m.light = !dark
	m.renderDetail()
	m.renderHelp()
}

func (m *Model) renderDetail() {
	if m.detail == nil {
		return
	}
	m.detail.SetContent(m.detailContent(m.cur, m.detail.Width(), m.tail))
}

// detailContent is the whole detail body of p at width w: title, facts, the Why, Decisions and Log
// sections, and the pane tail when there is one.
func (m *Model) detailContent(p plan.Plan, w int, tail string) string {
	wrap := lipgloss.NewStyle().Width(w) // word wrap here; the viewport's SoftWrap breaks mid-word
	var facts []string
	for _, s := range []string{p.Status, p.Project + "/" + p.Slug, p.Repo} {
		if s != "" && s != "/" {
			facts = append(facts, s)
		}
	}
	var b strings.Builder
	b.WriteString(bold.Render(p.Title) + "\n")
	b.WriteString(faint.Render(strings.Join(facts, " · ")) + "\n")
	if len(p.PRs) > 0 {
		b.WriteString(faint.Render("PRs ") + prMarks(p, p.PRs, m.states) + "\n")
		for _, l := range prErrLines(p, m.states, m.prErr) {
			b.WriteString(l + "\n")
		}
	}
	if n := m.tokens[p.Label()]; n > 0 {
		c := faint
		if lim := m.cfg.HandoverTokens; lim > 0 {
			if n >= lim {
				c = yellow
			}
			b.WriteString(faint.Render("context ") + c.Render(kTokens(n)+" / "+kTokens(lim)) + "\n")
		} else {
			b.WriteString(faint.Render("context ") + kTokens(n) + "\n")
		}
	}
	if len(p.BlockedBy) > 0 {
		b.WriteString(faint.Render("blocked by ") + strings.Join(p.BlockedBy, ", ") + "\n")
	}
	content := wrap.Render(b.String()) + "\n"

	var md []string
	why, dec := p.Section("Why"), p.Section("Decisions")
	if why == "" && dec == "" { // plans not written to the template: show the whole body
		body := strings.TrimSpace(p.Body)
		if rest, ok := strings.CutPrefix(body, "# "+p.Title); ok && (rest == "" || rest[0] == '\n') {
			body = strings.TrimSpace(rest) // the title is already on the first line
		}
		md = append(md, body)
	}
	for _, st := range [][2]string{{"Why", why}, {"Decisions", dec}} {
		if st[1] != "" {
			md = append(md, "## "+st[0]+"\n\n"+st[1])
		}
	}
	body, log := tidy(strings.Join(md, "\n\n")), p.Section("Log")
	if strings.TrimSpace(body+log) != "" {
		now := time.Now()
		content += m.cached(body+"\x00"+log+"\x00"+now.Format(time.DateOnly), w, func() string {
			var parts []string
			// The Log's entries are rendered one by one, so each piece gets every link definition.
			es := p.Entries()
			_, defs := splitDefs(body)
			defs += logDefs(es)
			if strings.TrimSpace(body) != "" {
				parts = append(parts, m.renderMarkdown(m.withDefs(body, defs), w, false))
			}
			if log != "" {
				parts = append(parts, m.renderMarkdown("## Log", w, false), m.timeline(es, w, now, defs))
			}
			return strings.Join(parts, "\n\n")
		}) + "\n"
	}
	if tail != "" {
		lines := strings.Split(strings.TrimRight(tail, "\n"), "\n")
		lines = lines[max(0, len(lines)-paneTail):]
		content += wrap.Render("\n"+strong.Render("Pane")+"\n"+strings.Join(lines, "\n")) + "\n"
	}
	return content
}

var (
	ghURL   = regexp.MustCompile(`(\]\()?<?https://github\.com/([\w.-]+/[\w.-]+)/(?:issues|pull)/(\d+)(?:/[\w/-]*)?(#issuecomment-\d+)?(?:[?#][^\s)>.,;]*)?>?`)
	isoDate = regexp.MustCompile(`\b(\d{4})-(\d{2})-(\d{2})\b`)
	refDef  = regexp.MustCompile(`^ {0,3}\[[^\]]+\]:`)
)

// tidy readies plan markdown for the detail view: bare GitHub issue and PR URLs become
// owner/repo#n refs (a [text](url) link keeps its URL), and ISO dates get non-breaking
// hyphens so wrapping never splits one. Code, link reference definitions and words that
// hold a path or link are left alone, so nothing copyable or clickable changes.
func tidy(md string) string {
	lines := strings.Split(md, "\n")
	fence := ""
	for i, l := range lines {
		t := strings.TrimLeft(l, " ")
		switch {
		case fence != "":
			if strings.HasPrefix(t, fence) {
				fence = ""
			}
			continue
		case strings.HasPrefix(t, "```"), strings.HasPrefix(t, "~~~"):
			fence = t[:3]
			continue
		case refDef.MatchString(l):
			continue
		}
		parts := strings.Split(l, "`") // odd parts are inline code
		for j := 0; j < len(parts); j += 2 {
			parts[j] = tidyText(parts[j])
		}
		lines[i] = strings.Join(parts, "`")
	}
	return strings.Join(lines, "\n")
}

func tidyText(s string) string {
	s = ghURL.ReplaceAllStringFunc(s, func(u string) string {
		if strings.HasPrefix(u, "](") {
			return u
		}
		g := ghURL.FindStringSubmatch(u)
		ref := g[2] + "#" + g[3]
		if g[4] != "" {
			ref += " comment"
		}
		return ref
	})
	words := strings.Split(s, " ")
	for i, w := range words {
		if !strings.Contains(w, "/") && !strings.Contains(w, "](") {
			words[i] = isoDate.ReplaceAllString(w, "$1\u2011$2\u2011$3")
		}
	}
	return strings.Join(words, " ")
}

// mdCache holds the last rendered detail body; its inputs fix the output.
type mdCache struct {
	in    string
	w     int
	light bool
	out   string
}

// cached returns render's output for in at width w, kept because renderDetail runs on every
// reload and pane tick. in must name everything render depends on besides w and the theme.
func (m *Model) cached(in string, w int, render func() string) string {
	if m.pal == nil || m.md == nil { // no theme yet: the plain text must not outlive it
		return render()
	}
	if c := m.md; c.in != in || c.w != w || c.light != m.light || c.out == "" {
		*m.md = mdCache{in: in, w: w, light: m.light, out: render()}
	}
	return m.md.out
}

// renderMarkdown renders md with Glamour at width w, in the dim colour if dim is set.
// On an error it falls back to the raw text, wrapped.
func (m *Model) renderMarkdown(md string, w int, dim bool) string {
	if m.pal == nil { // background unknown: either Glamour style could be unreadable, so stay plain
		return lipgloss.NewStyle().Width(w).Render(md)
	}
	s := styles.DarkStyleConfig
	if m.light {
		s = styles.LightStyleConfig
	}
	margin := uint(0) // line up with the header and pane at column 0
	s.Document.Margin = &margin
	if dim {
		c := hex(m.pal.dim)
		s.Document.Color = &c
	}
	acc, blueHex, yes := hex(m.pal.accent), hex(m.pal.blue), true
	for _, h := range []*gansi.StyleBlock{&s.H1, &s.H2, &s.H3, &s.H4, &s.H5, &s.H6} {
		h.Prefix, h.Suffix, h.BackgroundColor, h.Color, h.Bold = "", "", nil, &acc, &yes
	}
	s.Code.Prefix, s.Code.Suffix, s.Code.BackgroundColor, s.Code.Color = "", "", nil, &blueHex
	// Glamour wraps a quote as if its bar were Indent (1) columns wide; "│ " is 2, so every quoted
	// line overflows and re-wraps without its bar. "▏" is one column and still leaves a gap.
	bar := "▏"
	s.BlockQuote.IndentToken = &bar
	r, err := glamour.NewTermRenderer(glamour.WithStyles(s), glamour.WithWordWrap(w))
	if err != nil {
		return lipgloss.NewStyle().Width(w).Render(md)
	}
	out, err := r.Render(md)
	if err != nil {
		return lipgloss.NewStyle().Width(w).Render(md)
	}
	return strings.Trim(out, "\n") // not TrimSpace: Glamour pads lines with spaces
}

func (m Model) View() tea.View {
	var s string
	switch {
	case m.help != nil:
		s = m.helpScreen()
	case m.detail != nil:
		w := m.contentWidth()
		f := m.footerLines(w, hintLine(m.hints(m.cur)), "esc back · ? help")
		bodyH := max(1, m.height-1-lipgloss.Height(f))
		d := *m.detail // a copy, shortened for a wrapped footer
		d.SetHeight(bodyH)
		s = screen([]string{m.header(w, m.cur.Project+"/"+m.cur.Slug)}, d.View(), bodyH, f)
	default:
		s = m.listScreen()
	}
	v := tea.NewView(m.overlay(s))
	v.AltScreen = true                    // no BackgroundColor: Rex redraws a pre-switch bg over one set after a theme report
	v.MouseMode = tea.MouseModeCellMotion // the lowest mode that reports clicks and the wheel
	return v
}
