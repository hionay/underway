package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStatusCmd(t *testing.T) {
	root := mkPlans(t, map[string]string{"p/x.md": draftPlan})
	f := filepath.Join(root, "p", "x.md")
	if err := statusCmd(root, []string{"p/x", "active"}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(f); !strings.Contains(string(b), "status: active\n") {
		t.Errorf("got %q", b)
	}
	for _, c := range []struct{ status, err string }{
		{"ready", "ready is set by you in the TUI (r, d, x)"},
		{"done", "done is set by you in the TUI (r, d, x)"},
		{"dropped", "dropped is set by you in the TUI (r, d, x)"},
		{"bogus", "status must be draft or active"},
	} {
		err := statusCmd(root, []string{"p/x", c.status})
		if err == nil || err.Error() != c.err {
			t.Errorf("%s: err %v", c.status, err)
		}
	}
	if b, _ := os.ReadFile(f); !strings.Contains(string(b), "status: active\n") {
		t.Errorf("refused statuses changed the file: %q", b)
	}
	if err := statusCmd(root, []string{"p/x"}); err == nil {
		t.Error("want a usage error")
	}

	for _, st := range []string{"done", "dropped"} {
		root := mkPlans(t, map[string]string{"p/y.md": "---\nstatus: " + st + "\n---\n# Y\n"})
		if err := statusCmd(root, []string{"y", "active"}); err == nil || !strings.Contains(err.Error(), "you reopen it") {
			t.Errorf("%s: err %v", st, err)
		}
		if b, _ := os.ReadFile(filepath.Join(root, "p", "y.md")); !strings.Contains(string(b), "status: "+st) {
			t.Errorf("%s plan changed: %q", st, b)
		}
	}
}
