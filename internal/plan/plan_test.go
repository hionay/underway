package plan

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const root = "../../testdata/plans"

func TestLoad(t *testing.T) {
	cases := map[string]string{ // rel -> status
		"alpha/active.md":    "active",
		"alpha/broken.md":    Invalid,
		"alpha/nofront.md":   "draft",
		"beta/done.md":       "done",
		"beta/unclosed.md":   "draft",
		"beta/listrepo.md":   "active",
		"beta/nullstatus.md": "draft",
	}
	for rel, want := range cases {
		p, err := Load(root, root+"/"+rel)
		if err != nil {
			t.Fatal(err)
		}
		if p.Status != want || p.Rel != rel {
			t.Errorf("%s: status %q rel %q, want %q", rel, p.Status, p.Rel, want)
		}
	}
}

func TestLoadFields(t *testing.T) {
	p, err := Load(root, root+"/alpha/active.md")
	if err != nil {
		t.Fatal(err)
	}
	if p.Title != "Alpha one" || p.Repo != "o/r" || p.Project != "alpha" || p.Slug != "active" {
		t.Errorf("got %+v", p)
	}
	if !slices.Equal(p.PRs, []string{"1", "2"}) || !slices.Equal(p.BlockedBy, []string{"other"}) {
		t.Errorf("prs %v blocked_by %v", p.PRs, p.BlockedBy)
	}
	if got := p.Section("Why"); got != "Because." {
		t.Errorf("Why = %q", got)
	}
	if got := p.Section("Log"); got != "- 2026-01-01 a\n- 2026-01-02 b" {
		t.Errorf("Log = %q", got)
	}
}

// TestSectionFence: "## " lines inside a code fence are not headings, nested fences included.
func TestSectionFence(t *testing.T) {
	p := Plan{Body: "## Why\nw\n\n````markdown\n## Why\n```sh\necho\n```\n## Log\n- 2026-01-01 a\n````\n\n~~~\n## Log\n~~~\n\n## Log\n- 2026-12-09 real\n"}
	if got := p.Section("Log"); got != "- 2026-12-09 real" {
		t.Errorf("Log = %q", got)
	}
	if got := p.Section("Why"); !strings.HasPrefix(got, "w\n\n````markdown") || !strings.HasSuffix(got, "~~~\n## Log\n~~~") {
		t.Errorf("Why = %q", got)
	}
	for name, body := range map[string]string{
		"inline code": "## Why\n```code``` is inline\n\n## Log\n- 2026-12-09 x\n",
		"list fence":  "## Why\n- run:\n- ```sh\n  make\n  ```\n1. ~~~\n   ## not a heading\n   ~~~\n\n## Log\n- 2026-12-09 x\n",
	} {
		if got := (Plan{Body: body}).Section("Log"); got != "- 2026-12-09 x" {
			t.Errorf("%s: Log = %q", name, got)
		}
	}
}

func TestLastLog(t *testing.T) {
	p := Plan{Body: "## Log\n- 2026-01-01 a\n- 2026-01-02 b\n\n## Other\nx\n"}
	if got := p.LastLog(); got != "- 2026-01-02 b" {
		t.Errorf("got %q", got)
	}
	if got := (Plan{Body: "## Why\nx\n"}).LastLog(); got != "" {
		t.Errorf("no Log: got %q", got)
	}
}

func TestList(t *testing.T) {
	ps, err := List(root, "*", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range ps {
		if p.Hidden() {
			t.Errorf("%s listed without -a", p.Rel)
		}
	}
	all, _ := List(root, "beta", true)
	if len(all) != 4 {
		t.Errorf("beta -a: %d plans, want 4", len(all))
	}
}

func TestStamp(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "p"), 0o755); err != nil {
		t.Fatal(err)
	}
	s0 := Stamp(dir)
	if Stamp(dir) != s0 {
		t.Fatal("stamp changed with no change")
	}
	f := filepath.Join(dir, "p", "x.md")
	if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	s1 := Stamp(dir)
	if s1 == s0 {
		t.Error("new file: stamp unchanged")
	}
	t0 := time.Date(2025, 1, 1, 0, 0, 0, 0, time.Local)
	if err := os.Chtimes(f, t0, t0); err != nil {
		t.Fatal(err)
	}
	s2 := Stamp(dir)
	if s2 == s1 {
		t.Error("mtime: stamp unchanged")
	}
	if err := os.Remove(f); err != nil {
		t.Fatal(err)
	}
	if Stamp(dir) == s2 {
		t.Error("removed: stamp unchanged")
	}
}

func TestCreated(t *testing.T) {
	p, err := Load(root, root+"/alpha/active.md")
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2026, 1, 1, 0, 0, 0, 0, time.Local); !p.Created.Equal(want) {
		t.Errorf("active: %v, want %v", p.Created, want)
	}
	if want := time.Date(2026, 1, 2, 0, 0, 0, 0, time.Local); !p.Touched.Equal(want) {
		t.Errorf("active touched: %v, want %v", p.Touched, want)
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "p", "x.md"), 0o755); err != nil { // a dir named x.md fails to read
		t.Fatal(err)
	}
	dated := filepath.Join(dir, "p", "dated.md")
	undated := filepath.Join(dir, "p", "undated.md")
	if err := os.WriteFile(dated, []byte("# D\n\n## Log\n- note\n- 2026-01-011 not a date\n- 2026-03-04 x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(undated, []byte("# U\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t0 := time.Date(2025, 5, 6, 7, 8, 9, 0, time.Local)
	if err := os.Chtimes(undated, t0, t0); err != nil {
		t.Fatal(err)
	}
	ps, err := List(dir, "*", true)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Plan{}
	for _, p := range ps {
		got[p.Slug] = p
	}
	if want := time.Date(2026, 3, 4, 0, 0, 0, 0, time.Local); !got["dated"].Created.Equal(want) {
		t.Errorf("dated: %v", got["dated"].Created)
	}
	if !got["undated"].Created.Equal(t0) || !got["undated"].Touched.Equal(t0) {
		t.Errorf("undated: created %v, touched %v", got["undated"].Created, got["undated"].Touched)
	}
	if x := got["x"]; x.Status != Invalid || !x.Created.IsZero() {
		t.Errorf("x: %+v", x)
	}
}

func TestEntries(t *testing.T) {
	p := Plan{Body: "## Log\nintro\n- 2026-01-02 date only\n- 2026-01-03 14:32 with a time\n  more\n```\n- 2026-01-04 in a fence\n```\n" +
		"- 2026-01-05 25:99 bad time\n- 2026-01-055 no date\n- 2026-01-06\n"}
	at := func(d, h, m int) time.Time { return time.Date(2026, 1, d, h, m, 0, 0, time.Local) }
	want := []Entry{
		{Text: "intro"},
		{Time: at(2, 0, 0), Text: "date only"},
		{Time: at(3, 14, 32), Clock: true, Text: "with a time\n  more\n```\n- 2026-01-04 in a fence\n```"},
		{Time: at(5, 0, 0), Text: "25:99 bad time\n- 2026-01-055 no date"},
		{Time: at(6, 0, 0)},
	}
	got := p.Entries()
	if len(got) != len(want) {
		t.Fatalf("got %d entries: %+v", len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: got %+v, want %+v", i, got[i], want[i])
		}
	}
	if got := (Plan{Body: "# T\n"}).Entries(); len(got) != 0 {
		t.Errorf("no Log: %+v", got)
	}
}

// TestTouchedTime: a time in the last entry reaches Touched, so same-day plans sort by it.
func TestTouchedTime(t *testing.T) {
	f := filepath.Join(t.TempDir(), "x.md")
	if err := os.WriteFile(f, []byte("## Log\n- 2026-03-04 a\n- 2026-03-04 14:32 b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := Load(filepath.Dir(f), f)
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2026, 3, 4, 14, 32, 0, 0, time.Local); !p.Touched.Equal(want) || !p.Created.Equal(want.Add(-14*time.Hour-32*time.Minute)) {
		t.Errorf("created %v, touched %v", p.Created, p.Touched)
	}
}

// TestEntriesOpenFence: an unclosed fence inside an entry ends with it, as in markdown.
func TestEntriesOpenFence(t *testing.T) {
	for _, open := range []string{"  ```sh\n  x", "- ```sh\n  x"} {
		p := Plan{Body: "## Log\n- 2026-12-20 a\n" + open + "\n- 2026-12-21 b\n  ```\n  y\n  ```\n- 2026-12-22 c\n"}
		if es := p.Entries(); len(es) != 3 || es[2].Text != "c" {
			t.Errorf("%q: %+v", open, es)
		}
	}
}

// TestTouchedDateOnly: a date-only entry does not take back the time of one before it that day.
func TestTouchedDateOnly(t *testing.T) {
	at := func(d, h, m int) time.Time { return time.Date(2026, 3, d, h, m, 0, 0, time.Local) }
	for log, want := range map[string]time.Time{
		"- 2026-03-04 14:32 a\n- 2026-03-04 b\n":       at(4, 14, 32),
		"- 2026-03-04 14:32 a\n- 2026-03-05 b\n":       at(5, 0, 0),
		"- 2026-03-04 14:32 a\n- 2026-03-04 09:00 b\n": at(4, 9, 0),
	} {
		f := filepath.Join(t.TempDir(), "x.md")
		if err := os.WriteFile(f, []byte("## Log\n"+log), 0o644); err != nil {
			t.Fatal(err)
		}
		p, err := Load(filepath.Dir(f), f)
		if err != nil {
			t.Fatal(err)
		}
		if !p.Touched.Equal(want) {
			t.Errorf("%q: touched %v, want %v", log, p.Touched, want)
		}
	}
}

// TestBlockedByScalar: a plain blocked_by value is one blocker, not none.
func TestBlockedByScalar(t *testing.T) {
	for front, want := range map[string][]string{
		"blocked_by: db-migration": {"db-migration"},
		"blocked_by:":              nil,
		"blocked_by: ~":            nil,
		`blocked_by: ""`:           nil,
		"blocked_by: []":           nil,
		"blocked_by: [a, b]":       {"a", "b"},
	} {
		var p Plan
		parseFront(&p, "---\nstatus: ready\n"+front+"\n---\n")
		if p.Status != "ready" || !slices.Equal(p.BlockedBy, want) {
			t.Errorf("%q: status %s blocked by %q, want %q", front, p.Status, p.BlockedBy, want)
		}
	}
}

// A "# " heading ends the Log, as it does for AppendLog: text after it is not the last Log line.
func TestSectionEndsAtTitle(t *testing.T) {
	p := Plan{Body: "## Log\n- 2026-12-09 ASK: which?\n```sh\n# a comment\n```\n\n# Notes\nx\n"}
	if got, want := p.Section("Log"), "- 2026-12-09 ASK: which?\n```sh\n# a comment\n```"; got != want {
		t.Errorf("Log = %q, want %q", got, want)
	}
}
