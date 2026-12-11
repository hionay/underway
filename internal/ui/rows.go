package ui

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/list"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hionay/underway/internal/ghpr"
	"github.com/hionay/underway/internal/launch"
	"github.com/hionay/underway/internal/plan"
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

// rank returns ps sorted by status section, then plans that need you first, then most recently
// touched, then Rel. byProject puts the plans in project groups first: projects with a plan
// that needs you, then the most recently touched, then by name.
func rank(ps []plan.Plan, states map[string]ghpr.PR, status, ended map[string]string, byProject bool) []plan.Plan {
	out := slices.Clone(ps)
	needs := make(map[string]bool, len(out))
	projNeeds, newest := map[string]bool{}, map[string]time.Time{}
	for _, p := range out {
		needs[p.Rel] = need(p, states, status, ended) != ""
		projNeeds[p.Project] = projNeeds[p.Project] || needs[p.Rel]
		if p.Touched.After(newest[p.Project]) {
			newest[p.Project] = p.Touched
		}
	}
	slices.SortStableFunc(out, func(a, b plan.Plan) int {
		if byProject && a.Project != b.Project {
			if c := trueFirst(projNeeds[a.Project], projNeeds[b.Project]); c != 0 {
				return c
			}
			if c := newest[b.Project].Compare(newest[a.Project]); c != 0 {
				return c
			}
			return strings.Compare(a.Project, b.Project)
		}
		if c := section(a.Status) - section(b.Status); c != 0 {
			return c
		}
		if c := trueFirst(needs[a.Rel], needs[b.Rel]); c != 0 {
			return c
		}
		if c := b.Touched.Compare(a.Touched); c != 0 {
			return c
		}
		return strings.Compare(a.Rel, b.Rel)
	})
	return out
}

// trueFirst orders true before false.
func trueFirst(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return -1
	}
	return 1
}

// group is the box a row sits in: its project in the by-project view, else its status.
func (i item) group() string {
	if i.byProject {
		return i.p.Project
	}
	return i.p.Status
}

// path is a row's path column: the slug in project boxes, which name the project; else project/slug.
func (i item) path(boxed bool) string {
	if i.byProject && boxed {
		return i.p.Slug
	}
	return strings.TrimSuffix(i.p.Rel, ".md")
}

// prMarks is the PRs' part of a list row: a short ref and a colored state mark, plus CI and
// review for open PRs, for prs (some or all of p.PRs). The owner is dropped when it is the plan
// repo's owner, or with no repo when every one of p.PRs shares it.
func prMarks(p plan.Plan, prs []string, states map[string]ghpr.PR) string {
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
	for _, pr := range prs {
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

// listDelegate only tells the list how tall a row is: bubbles uses its height for PerPage.
// Its Render is never called, listBody draws the rows.
func listDelegate() list.DefaultDelegate {
	d := list.NewDefaultDelegate()
	d.SetHeight(3)
	d.SetSpacing(0)
	return d
}

// rowSpan is where row i sits in the list body: lines [start, end), and whether it opens or closes a box.
type rowSpan struct {
	start, end    int
	opens, closes bool
}

// spans lays the rows out: a top line (the box top it opens, else a blank line that separates it
// from the row above), two lines, and one for the box bottom it closes. With sections off the
// rows are one box.
func spans(items []list.Item, sections bool) []rowSpan {
	status := func(i int) string { return items[i].(item).group() }
	sp := make([]rowSpan, len(items))
	line := 0
	for i := range items {
		r := rowSpan{start: line, opens: i == 0 || (sections && status(i) != status(i-1)),
			closes: i == len(items)-1 || (sections && status(i) != status(i+1))}
		r.end = line + 3
		if r.closes {
			r.end++
		}
		sp[i], line = r, r.end
	}
	return sp
}

// scroll returns the first body line to show so row sel is on screen in h lines. When the first
// line is not a box top the renderer draws the box top over it: that is a row's blank top line,
// so sel's title stays visible.
func scroll(sp []rowSpan, sel, top, h int) int {
	if len(sp) == 0 || h <= 0 {
		return 0
	}
	sel = min(max(sel, 0), len(sp)-1)
	total := sp[len(sp)-1].end
	hi := sp[sel].start // highest top that still shows the row's title
	if !sp[sel].opens && h == 1 {
		hi++ // the blank top line alone would hide the row
	}
	top = max(top, sp[sel].end-h)
	top = min(top, hi)
	return min(max(top, 0), max(0, total-h))
}

// listBody draws the visible rows of l as status or project boxes, at most h lines from line top (moved
// as far as needed to keep the selected row on screen), w wide. Each row is its title with why it
// needs you on the right, then, indented under it, path, date and PRs in columns shared by every row.
func listBody(l list.Model, rs list.DefaultItemStyles, top, w, h int) string {
	items := l.VisibleItems()
	if h <= 0 || w < 7 {
		return ""
	}
	if len(items) == 0 {
		if l.FilterState() != list.Unfiltered {
			return faint.Render("no matches")
		}
		return faint.Render("no plans · ") + keyHints("n new plan")
	}
	sections := l.FilterState() == list.Unfiltered // filtered rows are in match order: one box
	sp := spans(items, sections)
	top = scroll(sp, l.Index(), top, h)
	inner := w - 6 // "│ ", the mark column and " │"

	pathW, stW, now := min(pathCol(items, sections), (w-2)*40/100), statusCol(items), time.Now()

	frame := lipgloss.NewStyle().Foreground(rs.NormalDesc.GetForeground())
	boxTop := func(group string) string {
		label := ""
		if sections {
			label = sectionLabel(items, group, w-3)
		}
		return frame.Render("╭─") + label + frame.Render(strings.Repeat("─", max(0, w-3-ansi.StringWidth(label)))+"╮")
	}
	filtering, dim := l.FilterState() == list.Filtering, l.FilterState() == list.Filtering && l.FilterValue() == ""

	var out []string
	for i, it := range items {
		r := sp[i]
		if r.end <= top || r.start >= top+h {
			continue
		}
		x := it.(item)
		title := rs.NormalTitle.UnsetPadding().Bold(true)
		sel := i == l.Index() && !filtering
		if sel {
			title = rs.SelectedTitle.UnsetBorderStyle().UnsetPadding().Bold(true)
		}

		tag := need(x.p, x.states, x.status, x.ended)
		tagW := 0
		if ansi.StringWidth(tag)+3 > inner { // too narrow for a tag and a title letter
			tag = ""
		}
		if tag != "" {
			tagW = ansi.StringWidth(tag) + 2
		}
		head := ansi.Truncate(x.p.Title, inner-tagW, "…")
		if f := l.FilterState(); f == list.Filtering || f == list.FilterApplied {
			head = lipgloss.StyleRunes(head, l.MatchesForItem(i), title.Inherit(rs.FilterMatch), title)
		} else {
			head = title.Render(head)
		}
		if tag != "" {
			head += strings.Repeat(" ", max(2, inner-ansi.StringWidth(head)-ansi.StringWidth(tag))) + needStyle[tag].Bold(true).Render(tag)
		}

		path := ansi.Truncate(x.path(sections), pathW, "…")
		// indented under its title, so the two lines read as one plan
		meta := "  " + faint.Render(path+strings.Repeat(" ", pathW-ansi.StringWidth(path)))
		if stW > 0 { // the box no longer says the status
			meta += "  " + styleOf(x.p.Status).Render(fmt.Sprintf("%-*s", stW, x.p.Status))
		}
		meta += faint.Render("  " + fmt.Sprintf("%*s", dateW, ago(x.p.Touched, now)))
		if prs := rowPRs(x.p, x.states); prs != "" {
			meta += "  " + prs
		}
		if _, _, ok := launch.PaneOf(x.panes, x.p); ok {
			meta += "  " + cyan.Render("▶ pane")
		}
		lines := []string{head, ansi.Truncate(meta, inner, "…")}
		if dim {
			for j, ln := range lines {
				lines[j] = rs.DimmedTitle.UnsetPadding().Render(ansi.Strip(ln))
			}
		}

		var rows []string
		if r.opens {
			rows = append(rows, boxTop(x.group()))
		} else {
			rows = append(rows, frame.Render("│"+strings.Repeat(" ", w-2)+"│"))
		}
		for k, ln := range lines {
			mark := "  "
			if sel && k == 0 { // a mark, not only colour: the selection must show without colour too
				mark = title.Render("›") + " "
			}
			rows = append(rows, frame.Render("│")+" "+mark+ln+strings.Repeat(" ", max(0, inner-ansi.StringWidth(ln)))+" "+frame.Render("│"))
		}
		if r.closes {
			rows = append(rows, frame.Render("╰"+strings.Repeat("─", w-2)+"╯"))
		}
		for k, ln := range rows {
			if at := r.start + k; at >= top && at < top+h {
				out = append(out, ln)
			}
		}
	}
	// A first line inside a box is replaced by the box's top, so the section label never scrolls away.
	// A box's own bottom stays: nothing of that box is left below it.
	if top > 0 && h > 1 {
		i := slices.IndexFunc(sp, func(r rowSpan) bool { return top >= r.start && top < r.end })
		if r := sp[i]; !(top == r.start && r.opens) && !(top == r.end-1 && r.closes) {
			out[0] = boxTop(items[i].(item).group())
		}
	}
	// A row's top line as the last line shows nothing of the row: say how many rows are below instead.
	if end := top + h; h > 1 && end < sp[len(sp)-1].end {
		if i := slices.IndexFunc(sp, func(r rowSpan) bool { return r.start == end-1 }); i >= 0 {
			more := faint.Render(ansi.Truncate(fmt.Sprintf("↓ %d more", len(sp)-i), inner, ""))
			if sp[i].opens { // the box above is closed: no sides
				out[len(out)-1] = "    " + more
			} else {
				out[len(out)-1] = frame.Render("│") + "   " + more + strings.Repeat(" ", max(0, inner-ansi.StringWidth(more))) + " " + frame.Render("│")
			}
		}
	}
	return strings.Join(out, "\n")
}

// dateW is the width of the last-touched column: ago's longest text, "11mo ago".
const dateW = 8

// pathCol is the widest path among items, as path(boxed) draws them.
func pathCol(items []list.Item, boxed bool) (pathW int) {
	for _, it := range items {
		pathW = max(pathW, ansi.StringWidth(it.(item).path(boxed)))
	}
	return pathW
}

// statusCol is the widest status among items in the by-project view, else 0: no status column.
func statusCol(items []list.Item) (w int) {
	for _, it := range items {
		if x := it.(item); x.byProject {
			w = max(w, ansi.StringWidth(x.p.Status))
		}
	}
	return w
}

// ago is how long before now t was, in calendar days: "today", "3d ago", "5w ago", "4mo ago",
// "2y ago"; "" for a zero t.
func ago(t, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	day := func(t time.Time) time.Time { y, m, d := t.Date(); return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	d := int(math.Round(day(now).Sub(day(t)).Hours() / 24))
	switch {
	case d < 1:
		return "today"
	case d < 14:
		return fmt.Sprintf("%dd ago", d)
	case d < 60:
		return fmt.Sprintf("%dw ago", d/7)
	case d < 365:
		return fmt.Sprintf("%dmo ago", d/30)
	}
	return fmt.Sprintf("%dy ago", d/365)
}

// rowPRs is the PRs' part of a list row: merged ones as a faint count, then the open and not yet
// known ones as prMarks shows them. Closed-unmerged ones are left out; the detail view lists all.
func rowPRs(p plan.Plan, states map[string]ghpr.PR) string {
	merged, open := 0, []string(nil)
	for _, pr := range p.PRs {
		switch states[ghpr.Key(p.Repo, pr)].State {
		case "MERGED":
			merged++
		case "CLOSED":
		default:
			open = append(open, pr)
		}
	}
	var out []string
	if merged > 0 {
		out = append(out, faint.Render(fmt.Sprintf("%d merged", merged)))
	}
	if s := prMarks(p, open, states); s != "" {
		out = append(out, s)
	}
	return strings.Join(out, "  ")
}

// fitWidth is the box width at which listBody truncates none of the items' rows.
func fitWidth(items []list.Item) int {
	pathW, stW := pathCol(items, true), statusCol(items)
	w := (pathW*100+39)/40 + 2 // listBody caps the path column at 40% of w-2
	for _, it := range items {
		x := it.(item)
		head := ansi.StringWidth(x.p.Title)
		if tag := need(x.p, x.states, x.status, x.ended); tag != "" {
			head += 2 + ansi.StringWidth(tag)
		}
		meta := 2 + pathW + 2 + dateW
		if stW > 0 {
			meta += 2 + stW
		}
		if prs := rowPRs(x.p, x.states); prs != "" {
			meta += 2 + ansi.StringWidth(prs)
		}
		if _, _, ok := launch.PaneOf(x.panes, x.p); ok {
			meta += 2 + ansi.StringWidth("▶ pane")
		}
		w = max(w, max(head, meta)+6) // "│ ", the mark column and " │"
	}
	return w
}

// sectionLabel is a box's title: its status in capitals or its project as named, and how many plans are in it, cut to max.
func sectionLabel(items []list.Item, group string, max int) string {
	n, st, name := 0, styleOf(group), strings.ToUpper(group)
	for _, it := range items {
		if x := it.(item); x.group() == group {
			n++
			if x.byProject {
				st, name = blue, group // a project keeps its directory's own case
			}
		}
	}
	// accent marks only the selection; the count is secondary
	return ansi.Truncate(st.Bold(true).Render(" "+name)+faint.Render(fmt.Sprintf(" %d ", n)), max, "")
}

// styleOf is a status's colour, faint for statuses without one.
func styleOf(status string) lipgloss.Style {
	if st, ok := statusStyle[status]; ok {
		return st
	}
	return faint
}
