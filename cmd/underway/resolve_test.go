package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func mkPlans(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for rel, body := range files {
		f := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

const draftPlan = "---\nstatus: draft\n---\n# T\n\n## Log\n- 2026-01-01 Captured.\n"

// A symlinked plans folder: the real path of a plan inside it still resolves.
func TestResolveSymlinkedRoot(t *testing.T) {
	real := mkPlans(t, map[string]string{"p/x.md": draftPlan})
	link := filepath.Join(t.TempDir(), "plans")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	for _, arg := range []string{filepath.Join(real, "p", "x.md"), filepath.Join(link, "p", "x.md")} {
		if got, err := resolve(link, arg); err != nil || got.Rel != "p/x.md" {
			t.Errorf("%s: %q, %v", arg, got.Rel, err)
		}
	}
}

func TestResolve(t *testing.T) {
	root := mkPlans(t, map[string]string{
		"p/x.md":    draftPlan,
		"p/solo.md": draftPlan,
		"q/x.md":    draftPlan,
		"q/gone.md": "---\nstatus: done\n---\n# G\n",
	})
	outside := filepath.Join(mkPlans(t, map[string]string{"other/o.md": draftPlan}), "other", "o.md")
	for _, c := range []struct {
		arg, rel, err string
	}{
		{filepath.Join(root, "p", "x.md"), "p/x.md", ""},
		{"p/x", "p/x.md", ""},
		{"p/x.md", "p/x.md", ""}, // as ls prints it, from any folder
		{"solo", "p/solo.md", ""},
		{"solo.md", "p/solo.md", ""},
		{"gone", "q/gone.md", ""}, // done plans resolve too
		{"x", "", "ambiguous"},
		{"nope", "", "no plan nope"},
		{"p/nope", "", "no plan p/nope"},
		{"../x", "", "no plan"},
		{filepath.Join(root, "p", "typo.md"), "", "no plan file"},
		{"./p/typo.md", "", "no plan file"},
		{outside, "", "outside the plans folder"},
	} {
		got, err := resolve(root, c.arg)
		if c.err != "" {
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Errorf("%s: err %v, want %q", c.arg, err, c.err)
			}
			continue
		}
		if err != nil || got.Rel != c.rel {
			t.Errorf("%s: got %q, %v, want %q", c.arg, got.Rel, err, c.rel)
		}
	}
}

// A plan file or project folder that links out of the plans folder is listed, so its path resolves too.
func TestResolveSymlinkedPlan(t *testing.T) {
	root := mkPlans(t, map[string]string{"p/x.md": draftPlan})
	out := mkPlans(t, map[string]string{"repo/y.md": draftPlan, "docs/z.md": draftPlan, "docs/other.md": draftPlan})
	link := filepath.Join(t.TempDir(), "plans")
	for from, to := range map[string]string{
		filepath.Join(root, "p", "linked.md"): filepath.Join(out, "docs", "z.md"),
		filepath.Join(root, "repo"):           filepath.Join(out, "repo"),
		filepath.Join(root, "p", "alias.md"):  filepath.Join(root, "p", "x.md"),
		link:                                  root,
	} {
		if err := os.Symlink(to, from); err != nil {
			t.Fatal(err)
		}
	}
	for arg, want := range map[string]string{
		filepath.Join(root, "p", "linked.md"): "p/linked.md",
		filepath.Join(root, "repo", "y.md"):   "repo/y.md",
		filepath.Join(link, "p", "linked.md"): "p/linked.md",
		filepath.Join(link, "p", "x.md"):      "p/x.md",      // not p/alias.md, the same file
		filepath.Join(out, "docs", "z.md"):    "p/linked.md", // the file itself
	} {
		if got, err := resolve(root, arg); err != nil || got.Rel != want {
			t.Errorf("%s: %q, %v, want %q", arg, got.Rel, err, want)
		}
	}
	if _, err := resolve(root, filepath.Join(out, "docs", "other.md")); err == nil || !strings.Contains(err.Error(), "outside the plans folder") {
		t.Errorf("unlinked file: %v", err)
	}
}
