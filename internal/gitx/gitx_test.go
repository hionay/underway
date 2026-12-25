package gitx

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/hionay/underway/internal/run"
)

func TestRepo(t *testing.T) {
	for url, want := range map[string]string{
		"git@github.com:o/r.git\n":   "o/r",
		"https://github.com/o/r/":    "o/r",
		"https://github.com/o/r.git": "o/r",
		"https://gitlab.com/o/r":     "",
		"":                           "",

		"https://user:token@github.com/o/r.git":  "o/r",
		"https://github.com:443/o/r.git":         "o/r",
		"ssh://git@github.com/o/r.git":           "o/r",
		"ssh://git@github.com:22/o/r.git":        "o/r",
		"ssh://git@ssh.github.com:443/o/r.git":   "o/r",
		"https://notgithub.com/o/r":              "",
		"https://gitlab.com/mirror/github.com/r": "",
		"/src/github.com/o/r":                    "",
		"git@github.com:":                        "",
	} {
		f := &run.Fake{Fn: func(string, []string) ([]byte, error) { return nil, nil }}
		if got := Repo(context.Background(), f, url); got != want {
			t.Errorf("Repo(%q) = %q, want %q", url, got, want)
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

// The host of an SSH URL can be an alias from ~/.ssh/config, one per GitHub account.
func TestRepoHostAlias(t *testing.T) {
	for _, c := range []struct {
		url, want string
		calls     int
	}{
		{"git@github-work:o/r.git", "o/r", 1},
		{"ssh://git@github-work/o/r.git", "o/r", 1},
		{"git@gitlab.com:o/r.git", "", 1},
		{"git@github.com:o/r.git", "o/r", 0},
		{"https://github-work/o/r.git", "", 0},
		{"-oProxyCommand=x:o/r.git", "", 0},
		{"/src/r", "", 0},
	} {
		f := &run.Fake{Fn: func(_ string, args []string) ([]byte, error) {
			if args[len(args)-1] == "github-work" {
				return []byte("user git\nhostname github.com\nport 22\n"), nil
			}
			return []byte("hostname " + args[len(args)-1] + "\n"), nil
		}}
		if got := Repo(context.Background(), f, c.url); got != c.want || len(f.Calls()) != c.calls {
			t.Errorf("%s: got %q, want %q; calls %q", c.url, got, c.want, f.Calls())
		}
	}
}
