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
		{"solo", "p/solo.md", ""},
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
