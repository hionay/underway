package ui

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/list"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hionay/plandeck/internal/ghpr"
	"github.com/hionay/plandeck/internal/plan"
)

// need says why p needs you, or "". status holds every loaded plan's status by project/slug.
// Reasons are words, not keys: action keys are user config.
func need(p plan.Plan, states map[string]ghpr.PR, status, ended map[string]string) string {
	if p.Status == plan.Invalid {
		return "fix front matter"
	}
	if (p.Status == "ready" || p.Status == "active") && asks(p.LastLog()) {
		return "agent asks"
	}
	prs := make([]ghpr.PR, len(p.PRs))
	merged := 0
	for i, pr := range p.PRs {
		prs[i] = states[ghpr.Key(p.Repo, pr)]
		if prs[i].State == "MERGED" {
			merged++
		}
	}
	switch {
	case p.Status == "active" && len(prs) > 0 && merged == len(prs):
		return "close"
	case slices.ContainsFunc(prs, func(x ghpr.PR) bool { return x.State == "OPEN" && x.Checks == "fail" }):
		return "ci failed"
	case slices.ContainsFunc(prs, func(x ghpr.PR) bool { return x.State == "OPEN" && x.Review == "CHANGES_REQUESTED" }):
		return "changes requested"
	case p.Status == "ready" || p.Status == "active":
		if last, ok := ended[p.Label()]; ok && last == p.LastLog() { // its pane ended and no Log line came since
			return "no log line"
		}
		if p.Status == "active" {
			return ""
		}
		for _, b := range p.BlockedBy { // a blocker that is not loaded (done and hidden, or missing) does not count; g still runs preflight
			if s, ok := status[p.Project+"/"+b]; ok && s != "done" {
				return ""
			}
		}
		return "run"
	}
	return ""
}

// asks reports whether a Log line is "- YYYY-MM-DD ASK: ...": the agent stopped on a question for you.
func asks(line string) bool {
	rest, ok := strings.CutPrefix(line, "- ")
	if !ok || len(rest) < 11 {
		return false
	}
	if _, err := time.Parse(time.DateOnly, rest[:10]); err != nil {
		return false
	}
	return strings.HasPrefix(rest[10:], " ASK:")
}

// sections is the order of the list's status sections; other statuses go last.
var sections = []string{plan.Invalid, "active", "ready", "draft", "done", "dropped"}

func section(status string) int {
	if i := slices.Index(sections, status); i >= 0 {
		return i
	}
	return len(sections)
}

// rank returns ps sorted by status section, then plans that need you first, then newest
// created, then Rel.
func rank(ps []plan.Plan, states map[string]ghpr.PR, status, ended map[string]string) []plan.Plan {
	out := slices.Clone(ps)
	needs := make(map[string]bool, len(out))
	for _, p := range out {
		needs[p.Rel] = need(p, states, status, ended) != ""
	}
	slices.SortStableFunc(out, func(a, b plan.Plan) int {
		if c := section(a.Status) - section(b.Status); c != 0 {
			return c
		}
		if na, nb := needs[a.Rel], needs[b.Rel]; na != nb {
			if na {
				return -1
			}
			return 1
		}
		if c := b.Created.Compare(a.Created); c != 0 {
			return c
		}
		return strings.Compare(a.Rel, b.Rel)
	})
	return out
}

// prLine is the PRs' part of a row and of the detail view: state, then CI and review marks.
func prLine(p plan.Plan, states map[string]ghpr.PR) string {
	var b strings.Builder
	for _, pr := range p.PRs {
		x, ok := states[ghpr.Key(p.Repo, pr)]
		if !ok {
			x.State = pending
		}
		ref := "#" + pr
		if strings.Contains(pr, "#") {
			ref = pr
		}
		fmt.Fprintf(&b, " %s:%s", ref, x.State)
		switch x.Checks {
		case "fail":
			b.WriteString(" ✗ci")
		case "pending":
			b.WriteString(" …ci")
		}
		switch x.Review {
		case "CHANGES_REQUESTED":
			b.WriteString(" changes")
		case "APPROVED":
			b.WriteString(" approved")
		}
	}
	return b.String()
}

// prMarks is the PRs' part of a list row: a short ref and a colored state mark, plus CI and
// review for open PRs. The owner is dropped when it is the plan repo's owner.
func prMarks(p plan.Plan, states map[string]ghpr.PR) string {
	owner, _, _ := strings.Cut(p.Repo, "/")
	if p.Repo == "" { // no single repo: drop the owner only when every PR shares it
		for i, pr := range p.PRs {
			o, _, ok := strings.Cut(pr, "/")
			if !ok || (i > 0 && o != owner) {
				owner = ""
				break
			}
			owner = o
		}
	}
	var out []string
	for _, pr := range p.PRs {
		x, ok := states[ghpr.Key(p.Repo, pr)]
		if !ok {
			x.State = pending
		}
		ref := "#" + pr
		if strings.Contains(pr, "#") {
			ref = strings.TrimPrefix(pr, owner+"/")
		}
		mark, ok := stateMark[x.State]
		if !ok {
			mark = faint.Render(x.State)
		}
		s := ref + " " + mark
		if x.State == "OPEN" {
			switch x.Checks {
			case "fail":
				s += red.Render(" ✗ci")
			case "pending":
				s += faint.Render(" …ci")
			}
			switch x.Review {
			case "CHANGES_REQUESTED":
				s += yellow.Render(" changes")
			case "APPROVED":
				s += green.Render(" approved")
			}
		}
		out = append(out, s)
	}
	return strings.Join(out, "  ")
}

// delegate draws each status section as a box titled with the status and its count. A plan
// is its top line (the box's top when it starts a section or a page, else blank sides), the
// title with why it needs you on the right, then status, path, date and PRs; a section's last
// plan also draws the box's bottom, which Model.fit leaves room for. Its embedded default
// delegate supplies styles.
type delegate struct{ list.DefaultDelegate }

func newDelegate(p palette, dark bool) delegate {
	d := list.NewDefaultDelegate()
	d.Styles = p.itemStyles(dark)
	d.SetHeight(3)
	d.SetSpacing(0)
	return delegate{d}
}

func (d delegate) Render(w io.Writer, m list.Model, index int, li list.Item) {
	i, ok := li.(item)
	if !ok || m.Width() < 5 {
		return
	}
	s := d.Styles
	frame := lipgloss.NewStyle().Foreground(s.NormalDesc.GetForeground())
	side, title := frame, s.NormalTitle.UnsetPadding()
	if index == m.Index() && m.FilterState() != list.Filtering {
		side, title = lipgloss.NewStyle().Foreground(s.SelectedTitle.GetForeground()), s.SelectedTitle.UnsetBorderStyle().UnsetPadding().Bold(true)
	}
	width := m.Width() - 4 // "│ " and " │"

	tag := need(i.p, i.states, i.status, i.ended)
	tagW := 0
	if ansi.StringWidth(tag)+3 > width { // too narrow for a tag and a title letter
		tag = ""
	}
	if tag != "" {
		tagW = ansi.StringWidth(tag) + 2
	}
	head := ansi.Truncate(i.p.Title, width-tagW, "…")
	if f := m.FilterState(); f == list.Filtering || f == list.FilterApplied {
		head = lipgloss.StyleRunes(head, m.MatchesForItem(index), title.Inherit(s.FilterMatch), title)
	} else {
		head = title.Render(head)
	}
	if tag != "" {
		head += strings.Repeat(" ", max(2, width-ansi.StringWidth(head)-ansi.StringWidth(tag))) + needStyle[tag].Bold(true).Render(tag)
	}

	st, ok := statusStyle[i.p.Status]
	if !ok {
		st = faint
	}
	meta := []string{st.Render(fmt.Sprintf("%-7s", i.p.Status)), strings.TrimSuffix(i.p.Rel, ".md")}
	if c := i.p.Created; !c.IsZero() {
		layout := "Jan 2"
		if c.Year() != time.Now().Year() {
			layout = "Jan 2 2006"
		}
		meta = append(meta, faint.Render(c.Format(layout)))
	}
	if prs := prMarks(i.p, i.states); prs != "" {
		meta = append(meta, prs)
	}
	if _, ok := i.panes[i.p.Label()]; ok {
		meta = append(meta, cyan.Render("▶ pane"))
	}
	lines := []string{head, ansi.Truncate(strings.Join(meta, "  "), width, "…")}
	if m.FilterState() == list.Filtering && m.FilterValue() == "" {
		for j, l := range lines {
			lines[j] = s.DimmedTitle.UnsetPadding().Render(ansi.Strip(l))
		}
	}

	items := m.VisibleItems()
	start, end := m.Paginator.GetSliceBounds(len(items))
	sections := m.FilterState() == list.Unfiltered // filtered rows are in match order: one box
	status := func(j int) string { return items[j].(item).p.Status }
	out := []string{strings.Repeat(" ", m.Width()-2)}
	if index == start || (sections && status(index-1) != i.p.Status) {
		label := ""
		if sections {
			label = sectionLabel(items, i.p.Status, m.Width()-3)
		}
		out[0] = frame.Render("╭─") + label + frame.Render(strings.Repeat("─", max(0, m.Width()-3-ansi.StringWidth(label)))+"╮")
	} else {
		out[0] = frame.Render("│" + out[0] + "│")
	}
	for _, l := range lines {
		out = append(out, side.Render("│")+" "+l+strings.Repeat(" ", max(0, width-ansi.StringWidth(l)))+" "+side.Render("│"))
	}
	if index == end-1 || (sections && status(index+1) != i.p.Status) {
		out = append(out, frame.Render("╰"+strings.Repeat("─", m.Width()-2)+"╯"))
	}
	fmt.Fprint(w, strings.Join(out, "\n"))
}

// sectionLabel is a section box's title: the status and how many plans have it, cut to max.
func sectionLabel(items []list.Item, status string, max int) string {
	n := 0
	for _, it := range items {
		if it.(item).p.Status == status {
			n++
		}
	}
	st, ok := statusStyle[status]
	if !ok {
		st = faint
	}
	return st.Bold(true).Render(ansi.Truncate(fmt.Sprintf(" %s %d ", strings.ToUpper(status), n), max, ""))
}
