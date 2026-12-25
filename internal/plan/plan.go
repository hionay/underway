// Package plan reads plan files: YAML front matter plus a markdown body.
package plan

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Invalid is the status shown for unreadable front matter.
const Invalid = "invalid"

type Plan struct {
	Path      string // absolute path
	Rel       string // path relative to the plans root, e.g. "proj/slug.md"
	Project   string
	Slug      string
	Status    string
	Repo      string
	PRs       []string
	BlockedBy []string
	Title     string
	Body      string // everything after the front matter
	// Created is the time of the first dated Log entry (midnight if it has only a date), else the file's mtime;
	// zero when the file could not be read.
	Created time.Time
	// Touched is the time of the last dated Log entry, or of an earlier one that day if the last
	// has only a date, else Created.
	Touched time.Time
}

// Label names the plan's pane; the project keeps same-slug plans in different projects apart.
func (p Plan) Label() string { return p.Project + "/" + p.Slug }

// Hidden reports whether the plan is left out of the default listing.
func (p Plan) Hidden() bool { return p.Status == "done" || p.Status == "dropped" }

// Dir returns the plans root: $PLANS_DIR, else ~/plans.
func Dir() string {
	if d := os.Getenv("PLANS_DIR"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "plans")
}

// List loads every root/<project>/*.md, project being a glob ("*" for all).
// Done and dropped plans are skipped unless all is set.
func List(root, project string, all bool) ([]Plan, error) {
	files, err := filepath.Glob(filepath.Join(root, project, "*.md"))
	if err != nil {
		return nil, err
	}
	var out []Plan
	for _, f := range files {
		p, err := Load(root, f)
		if err != nil { // one unreadable file (permissions, a dir named x.md) must not hide the rest
			rel, _ := filepath.Rel(root, f)
			p = Plan{Path: f, Rel: rel, Project: filepath.Base(filepath.Dir(f)), Slug: strings.TrimSuffix(filepath.Base(f), ".md"), Status: Invalid}
			p.Title = p.Slug
		}
		if all || !p.Hidden() {
			out = append(out, p)
		}
	}
	return out, nil
}

// Stamp changes when any root/*/*.md is added, removed, or changes mtime or size.
func Stamp(root string) string {
	files, _ := filepath.Glob(filepath.Join(root, "*", "*.md"))
	var b strings.Builder
	for _, f := range files {
		b.WriteString(f)
		if fi, err := os.Stat(f); err == nil {
			fmt.Fprintf(&b, " %d %d", fi.ModTime().UnixNano(), fi.Size())
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// Load reads one plan. A broken front matter gives Status Invalid, not an error;
// only a failed read is an error.
func Load(root, path string) (Plan, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Plan{}, err
	}
	rel, _ := filepath.Rel(root, path)
	p := Plan{
		Path:    path,
		Rel:     rel,
		Project: filepath.Base(filepath.Dir(path)),
		Slug:    strings.TrimSuffix(filepath.Base(path), ".md"),
		Status:  "draft",
	}
	p.Body = parseFront(&p, string(b))
	p.Title = p.Slug
	sc := bufio.NewScanner(strings.NewReader(p.Body))
	for sc.Scan() {
		if t, ok := strings.CutPrefix(sc.Text(), "# "); ok {
			p.Title = strings.TrimSpace(t)
			break
		}
	}
	for _, e := range p.Entries() {
		if p.Created.IsZero() {
			p.Created = e.Time
		}
		if e.Clock || e.Time.Format(time.DateOnly) != p.Touched.Format(time.DateOnly) {
			p.Touched = e.Time
		}
	}
	if p.Created.IsZero() {
		if fi, err := os.Stat(path); err == nil {
			p.Created = fi.ModTime()
		}
		p.Touched = p.Created
	}
	return p, nil
}

// parseFront fills the front matter fields and returns the body.
// Missing or null status means draft; unparsable front matter is Invalid.
func parseFront(p *Plan, s string) string {
	first, rest, _ := strings.Cut(s, "\n")
	if strings.TrimRight(first, "\r") != "---" {
		return s
	}
	var front string
	var body string
	found := false
	for off := 0; off <= len(rest); {
		line, after, more := strings.Cut(rest[off:], "\n")
		if strings.TrimRight(line, "\r") == "---" {
			front, body, found = rest[:off], after, true
			break
		}
		if !more {
			break
		}
		off += len(line) + 1
	}
	if !found { // yq reads an unclosed front matter as YAML up to EOF
		front, body = rest, rest
	}
	var fm struct {
		Status    *string     `yaml:"status"`
		Repo      yaml.Node   `yaml:"repo"` // lenient: a list here is not an error for yq
		PRs       []yaml.Node `yaml:"prs"`
		BlockedBy yaml.Node   `yaml:"blocked_by"` // lenient: yq never fails on it
	}
	if err := yaml.Unmarshal([]byte(front), &fm); err != nil {
		p.Status = Invalid
		return body
	}
	for _, n := range fm.PRs {
		if n.Kind != yaml.ScalarNode {
			p.Status = Invalid
			return body
		}
		p.PRs = append(p.PRs, n.Value)
	}
	if fm.Repo.Kind == yaml.ScalarNode {
		p.Repo = fm.Repo.Value
	}
	if n := fm.BlockedBy; n.Kind == yaml.ScalarNode && n.Tag != "!!null" && n.Value != "" {
		p.BlockedBy = []string{n.Value}
	}
	for _, n := range fm.BlockedBy.Content {
		if n.Kind == yaml.ScalarNode {
			p.BlockedBy = append(p.BlockedBy, n.Value)
		}
	}
	if fm.Status != nil {
		p.Status = *fm.Status
	}
	if p.Status == "" { // an empty status line counts as invalid
		p.Status = Invalid
	}
	return body
}

// Section returns the text under "## name" up to the next "## " heading, trimmed.
func (p Plan) Section(name string) string {
	var b strings.Builder
	in, f := false, fence("")
	for line := range strings.SplitSeq(p.Body, "\n") {
		if !f.step(line) && (strings.HasPrefix(line, "# ") || strings.HasPrefix(line, "## ")) { // as in AppendLog
			if in {
				break
			}
			h, ok := strings.CutPrefix(line, "## ")
			in = ok && strings.TrimSpace(h) == name
			continue
		}
		if in {
			b.WriteString(line)
			b.WriteByte('\n')
		}
	}
	return strings.TrimSpace(b.String())
}

// fence is the marker of the open code fence, "" outside one.
type fence string

// step moves past line and reports whether it is a fence line or inside a fence,
// so a "## " there is not a heading. A fence closes only on a run of its own
// character at least as long as the opener, so ``` inside ```` stays text.
func (f *fence) step(line string) bool {
	t := strings.TrimLeft(line, " ")
	if *f == "" {
		t = afterMarker(t) // a list item can open a fence on its marker line: "- ```sh"
		for _, c := range []string{"`", "~"} {
			// a backtick after a ``` opener makes it inline code, not a fence
			if n := len(t) - len(strings.TrimLeft(t, c)); n >= 3 && !(c == "`" && strings.Contains(t[n:], "`")) {
				*f = fence(t[:n])
				return true
			}
		}
		return false
	}
	if strings.HasPrefix(t, string(*f)) && strings.Trim(t, string((*f)[:1])+" \r") == "" {
		*f = ""
	}
	return true
}

// afterMarker strips a leading list marker ("- ", "* ", "+ ", "1. ", "1) ") from t.
func afterMarker(t string) string {
	n := len(t) - len(strings.TrimLeft(t, "0123456789"))
	switch {
	case n == 0 && len(t) > 1 && strings.ContainsRune("-*+", rune(t[0])) && t[1] == ' ':
		return strings.TrimLeft(t[2:], " ")
	case n > 0 && len(t) > n+1 && (t[n] == '.' || t[n] == ')') && t[n+1] == ' ':
		return strings.TrimLeft(t[n+2:], " ")
	}
	return t
}

// Entry is one entry of the Log: a dated bullet and the lines under it.
type Entry struct {
	Time  time.Time // local; zero for text above the first dated bullet
	Clock bool      // the bullet has a time of day, not only a date
	Text  string    // what follows the date and time
}

// Entries returns the Log's entries in file order. Text above the first dated bullet comes
// first, as an entry with a zero Time.
func (p Plan) Entries() []Entry {
	log := p.Section("Log")
	if log == "" {
		return nil
	}
	var es []Entry
	f, inItem := fence(""), false // inItem: the open fence is inside a bullet and ends with it
	for line := range strings.SplitSeq(log, "\n") {
		line = strings.TrimRight(line, "\r")
		if e, ok := ParseEntry(line); ok && (f == "" || inItem) {
			es = append(es, e)
			f = ""
			continue
		}
		if was := f; f.step(line) && was == "" {
			inItem = strings.HasPrefix(line, "  ") || afterMarker(line) != line
		}
		if len(es) == 0 {
			es = append(es, Entry{Text: line})
			continue
		}
		es[len(es)-1].Text += "\n" + line
	}
	for i := range es {
		es[i].Text = strings.TrimRight(es[i].Text, " \n")
	}
	return es
}

// ParseEntry reads a "- YYYY-MM-DD [HH:MM] text" line; ok is false for any other line.
func ParseEntry(line string) (e Entry, ok bool) {
	rest, ok := strings.CutPrefix(line, "- ")
	if !ok {
		return Entry{}, false
	}
	date, text, _ := strings.Cut(rest, " ")
	t, err := time.ParseInLocation(time.DateOnly, date, time.Local)
	if err != nil {
		return Entry{}, false
	}
	e = Entry{Time: t, Text: text}
	clock, text, _ := strings.Cut(text, " ")
	if t, err := time.ParseInLocation(logTime, date+" "+clock, time.Local); err == nil && len(clock) == 5 {
		e = Entry{Time: t, Clock: true, Text: text}
	}
	return e, true
}

// LastLog returns the last non-blank line of the Log section, trimmed, or "".
func (p Plan) LastLog() string {
	log := p.Section("Log")
	return strings.TrimSpace(log[strings.LastIndexByte(log, '\n')+1:])
}
