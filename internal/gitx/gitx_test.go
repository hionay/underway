package gitx

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/hionay/underway/internal/run"
)

func TestRepoFromURL(t *testing.T) {
	for url, want := range map[string]string{
		"git@github.com:o/r.git\n":   "o/r",
		"https://github.com/o/r/":    "o/r",
		"https://github.com/o/r.git": "o/r",
		"https://gitlab.com/o/r":     "",
		"":                           "",
	} {
		if got := RepoFromURL(url); got != want {
			t.Errorf("RepoFromURL(%q) = %q, want %q", url, got, want)
		}
	}
}

func TestIsMainCheckout(t *testing.T) {
	dir := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	sub := filepath.Join(dir, "sub")
	os.Mkdir(sub, 0o755)
	ctx, r := context.Background(), run.Exec{}
	if !IsMainCheckout(ctx, r, dir) {
		t.Error("repo root rejected")
	}
	if IsMainCheckout(ctx, r, sub) || IsMainCheckout(ctx, r, t.TempDir()) {
		t.Error("subfolder or non-repo accepted")
	}
}
