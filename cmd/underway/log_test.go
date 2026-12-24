package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLogCmd(t *testing.T) {
	root := mkPlans(t, map[string]string{"p/x.md": draftPlan})
	now := time.Date(2026, 12, 20, 14, 32, 0, 0, time.Local)
	if err := logCmd(root, []string{"x", "did", "a", "thing"}, now); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(root, "p", "x.md"))
	if !strings.HasSuffix(string(b), "- 2026-01-01 Captured.\n- 2026-12-20 14:32 did a thing\n") {
		t.Errorf("got %q", b)
	}
	for _, args := range [][]string{nil, {"x"}, {"x", " "}, {"nope", "hi"}} {
		if err := logCmd(root, args, now); err == nil {
			t.Errorf("%q: want an error", args)
		}
	}
}
