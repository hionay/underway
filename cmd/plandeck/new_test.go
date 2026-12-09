package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hionay/plandeck/internal/run"
)

func TestNewOutsideRepo(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "todo")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	root := t.TempDir()
	f := &run.Fake{Fn: func(string, []string) ([]byte, error) { return nil, errors.New("not a git repository") }}
	var b strings.Builder
	if err := newPlan(context.Background(), &b, f, root, []string{"mvp", "Todo", "app"}); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(root, "todo", "mvp.md")
	if strings.TrimSpace(b.String()) != want {
		t.Fatalf("printed %q, want %q", b.String(), want)
	}
	got, err := os.ReadFile(want)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "repo: \n") || !strings.Contains(string(got), "# Todo app\n") {
		t.Errorf("got %q", got)
	}
}
