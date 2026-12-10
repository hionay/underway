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
	// Created is local midnight of the first dated Log line, else the file's mtime;
	// zero when the file could not be read.
	Created time.Time
	// Touched is local midnight of the last dated Log line, else Created.
	Touched time.Time
}

// Label names the plan's Rex pane; the project keeps same-slug plans in different projects apart.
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
	for line := range strings.SplitSeq(p.Section("Log"), "\n") {
		if len(line) >= 12 && strings.HasPrefix(line, "- ") && (len(line) == 12 || line[12] == ' ') {
			if t, err := time.ParseInLocation(time.DateOnly, line[2:12], time.Local); err == nil {
				if p.Created.IsZero() {
					p.Created = t
				}
				p.Touched = t
			}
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

// parseFront fills the front matter fields and returns the body. Mirrors the
// `plans` yq query: missing or null status means draft; anything yq would fail on is Invalid.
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
	for _, n := range fm.BlockedBy.Content {
		if n.Kind == yaml.ScalarNode {
			p.BlockedBy = append(p.BlockedBy, n.Value)
		}
	}
	if fm.Status != nil {
		p.Status = *fm.Status
	}
	if p.Status == "" { // yq prints an empty line, `plans` turns that into invalid
		p.Status = Invalid
	}
	return body
}

// Section returns the text under "## name" up to the next "## " heading, trimmed.
func (p Plan) Section(name string) string {
	var b strings.Builder
	in, f := false, fence("")
	for line := range strings.SplitSeq(p.Body, "\n") {
		if !f.step(line) && strings.HasPrefix(line, "## ") {
			if in {
				break
			}
			in = strings.TrimSpace(line[3:]) == name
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

// LastLog returns the last non-blank line of the Log section, trimmed, or "".
func (p Plan) LastLog() string {
	log := p.Section("Log")
	return strings.TrimSpace(log[strings.LastIndexByte(log, '\n')+1:])
}
