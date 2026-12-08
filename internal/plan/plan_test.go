package plan

import (
	"slices"
	"testing"
)

const root = "../../testdata/plans"

func TestLoad(t *testing.T) {
	cases := map[string]string{ // rel -> status, as `plans -a` prints it for the same fixtures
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
