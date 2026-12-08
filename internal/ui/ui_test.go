package ui

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/hionay/plandeck/internal/config"
	"github.com/hionay/plandeck/internal/plan"
	"github.com/hionay/plandeck/internal/run"
)

// TestListFlow drives the list: rows load with PR states, close is refused for open PRs,
// and x then y drops the selected plan on disk.
func TestListFlow(t *testing.T) {
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS("../../testdata/plans")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PLANS_DIR", root)
	t.Setenv("REX_BLOCK", "")
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(cfgPath, []byte("[projects]\nalpha = \""+t.TempDir()+"\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	r := &run.Fake{Fn: func(name string, args []string) ([]byte, error) {
		if name == "gh" {
			return []byte("OPEN\n"), nil
		}
		return nil, nil
	}}

	tm := teatest.NewTestModel(t, New(cfg, r), teatest.WithInitialTermSize(120, 30))
	wait := func(s string) {
		t.Helper()
		teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte(s)) },
			teatest.WithDuration(3*time.Second))
	}
	wait("#1:OPEN")
	tm.Type("c")
	wait("not every PR is MERGED")
	tm.Type("x")
	wait("to dropped? y/n")
	tm.Type("y")
	wait("set to dropped")
	tm.Type("q")
	tm.WaitFinished(t, teatest.WithFinalTimeout(3*time.Second))

	p, err := plan.Load(root, filepath.Join(root, "alpha", "active.md"))
	if err != nil || p.Status != "dropped" {
		t.Errorf("status %q, %v", p.Status, err)
	}
	for _, c := range r.Calls() {
		if !strings.HasPrefix(c, "gh ") {
			t.Errorf("unexpected call %q", c)
		}
	}
}
