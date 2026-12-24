package ui

import (
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/hionay/underway/internal/plan"
)

const (
	headMax   = 80 // the longest headline, in characters
	labelMax  = 12 // a colon this early ends a label like "PR 20:", not a headline
	logGutter = 9  // "  15:04  "
)

// timeline renders the last logTail entries at width w, newest first and grouped by day: the
// time in its own column, then the headline, then the details dimmed. defs are the plan's link
// reference definitions.
func (m *Model) timeline(es []plan.Entry, w int, now time.Time, defs string) string {
	if len(es) == 1 && es[0].Time.IsZero() { // no dated entry: plain markdown
		lines := strings.Split(es[0].Text, "\n")
		return m.renderMarkdown(m.withDefs(tidy(strings.Join(lines[max(0, len(lines)-logTail):], "\n")), defs), w, false)
	}
	es = es[max(0, len(es)-logTail):]
	inner := max(1, w-logGutter)
	var blocks []string
	day := ""
	for i := len(es) - 1; i >= 0; i-- {
		e := es[i]
		var b strings.Builder
		if d := dayTitle(e.Time, now); d != day {
			day = d
			b.WriteString(strong.Render(d) + "\n")
		}
		head, rest := tidy(entryText(e)), ""
		if m.pal != nil { // the plain text keeps its definitions where they are
			head, _ = splitDefs(head)
		}
		if !e.Time.IsZero() { // text above the first entry is no entry: it has no headline
			head, rest = headline(head)
		}
		text := m.renderMarkdown(m.withDefs(head, defs), inner, false)
		if strings.TrimSpace(rest) != "" {
			text += "\n" + m.renderMarkdown(m.withDefs(rest, defs), inner, true)
		}
		gutter := strings.Repeat(" ", logGutter)
		for j, l := range strings.Split(text, "\n") {
			switch {
			case j > 0:
				b.WriteString("\n" + gutter + l)
			case e.Clock:
				b.WriteString("  " + cyan.Render(e.Time.Format("15:04")) + "  " + l)
			default:
				b.WriteString(gutter + l)
			}
		}
		blocks = append(blocks, b.String())
	}
	return strings.Join(blocks, "\n\n")
}

// dayTitle heads a day's entries: "Today · 2026-12-24", "4d ago · 2026-12-20".
func dayTitle(t, now time.Time) string {
	if t.IsZero() {
		return "Undated"
	}
	date := t.Format(time.DateOnly)
	switch today := now.Format(time.DateOnly); {
	case date == today:
		return "Today · " + date
	case date > today: // a wrong clock or a typo
		return date
	}
	return ago(t, now) + " · " + date
}

// entryText is e's text as markdown of its own.
func entryText(e plan.Entry) string {
	if e.Time.IsZero() { // no bullet above it
		return e.Text
	}
	return unindent(e.Text)
}

// logDefs is every link reference definition in the entries.
func logDefs(es []plan.Entry) string {
	var b strings.Builder
	for _, e := range es {
		_, defs := splitDefs(entryText(e))
		b.WriteString(defs)
	}
	return b.String()
}

// linkDef matches a whole link reference definition: a destination and maybe a quoted title.
// refDef also takes footnotes and "[Note]: some text", which Glamour prints as text.
var linkDef = regexp.MustCompile(`^ {0,3}\[[^\]^][^\]]*\]:\s*(<[^>]*>|\S+)(\s+("[^"]*"|'[^']*'|\([^)]*\)))?\s*$`)

// splitDefs takes the link reference definitions outside code fences out of md, one per line.
func splitDefs(md string) (rest, defs string) {
	var keep []string
	fence := ""
	for _, l := range strings.Split(md, "\n") {
		t := strings.TrimLeft(l, " ")
		switch {
		case fence != "":
			if strings.HasPrefix(t, fence) {
				fence = ""
			}
		case strings.HasPrefix(t, "```"), strings.HasPrefix(t, "~~~"):
			fence = t[:3]
		case linkDef.MatchString(l):
			defs += t + "\n"
			continue
		}
		keep = append(keep, l)
	}
	return strings.Join(keep, "\n"), defs
}

// withDefs puts link reference definitions above md, where an unclosed fence can't swallow them.
// Glamour hides them; the plain text would not.
func (m *Model) withDefs(md, defs string) string {
	if m.pal == nil || defs == "" {
		return md
	}
	return defs + "\n" + md
}

// blockStart matches a line that starts a markdown block, so it does not continue a paragraph.
var blockStart = regexp.MustCompile("^\\s*($|[-*+] |\\d+[.)] |#{1,6} |[>|<]|```|~~~)")

// headline splits an entry into what happened and the details: at the first end of a sentence or
// clause within headMax characters that is not inside code, emphasis, brackets or a link. A short
// first paragraph is all headline; a long one with no such place, an ASK: and an ANSWER: come back whole.
func headline(text string) (head, rest string) {
	if strings.HasPrefix(text, "ASK:") || strings.HasPrefix(text, "ANSWER:") {
		return text, ""
	}
	line, more, _ := strings.Cut(text, "\n")
	for more != "" { // join a hard-wrapped paragraph
		next, after, _ := strings.Cut(more, "\n")
		if blockStart.MatchString(next) {
			break
		}
		line, more = strings.TrimRight(line, " ")+" "+strings.TrimSpace(next), after
	}
	if utf8.RuneCountInString(line) <= headMax {
		return line, more
	}
	n := 0
	for i, r := range line {
		if n++; n > headMax {
			break
		}
		if !strings.ContainsRune(".:;?!", r) || !strings.HasPrefix(line[i+1:], " ") || r == ':' && n <= labelMax {
			continue
		}
		if h := line[:i+1]; closed(h) && !strings.HasSuffix(h, "e.g.") && !strings.HasSuffix(h, "i.e.") {
			return h, strings.TrimSpace(strings.TrimSpace(line[i+1:]) + "\n" + more)
		}
	}
	return text, ""
}

// closed reports that s ends outside inline code, emphasis, brackets and links.
func closed(s string) bool {
	n := func(sub string) int { return strings.Count(s, sub) }
	return n("`")%2 == 0 && n("**")%2 == 0 && n("*")%2 == 0 && n("(") == n(")") && n("[") == n("]")
}

// unindent takes the two columns that put lines under their "- " bullet off every line but the
// first, so an entry's text reads as markdown of its own.
func unindent(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines[1:] {
		lines[i+1] = l[min(2, len(l)-len(strings.TrimLeft(l, " "))):]
	}
	return strings.Join(lines, "\n")
}
