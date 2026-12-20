package transcript

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestEscape(t *testing.T) {
	for in, want := range map[string]string{
		"/Users/x/api1/.claude/worktrees/k-2": "-Users-x-api1--claude-worktrees-k-2",
		"/a b/é_c":                            "-a-b---c",
	} {
		if got := Escape(in); got != want {
			t.Errorf("Escape(%q) = %q, want %q", in, got, want)
		}
	}
}

// session makes a fake home with one transcript folder for dir and returns home.
func session(t *testing.T, dir string, files map[string][]byte, mtimes map[string]time.Time) string {
	t.Helper()
	home := t.TempDir()
	proj := filepath.Join(home, ".claude", "projects", Escape(dir))
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, b := range files {
		f := filepath.Join(proj, name)
		if err := os.WriteFile(f, b, 0o644); err != nil {
			t.Fatal(err)
		}
		if mt, ok := mtimes[name]; ok {
			if err := os.Chtimes(f, mt, mt); err != nil {
				t.Fatal(err)
			}
		}
	}
	return home
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "transcripts", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestTokens(t *testing.T) {
	const dir = "/w/p/.claude/worktrees/s"
	home := session(t, dir, map[string][]byte{"a.jsonl": fixture(t, "main_then_sidechain.jsonl")}, nil)
	n, mt, err := Tokens(home, dir)
	if err != nil || n != 142010 || mt.IsZero() {
		t.Errorf("got %d %v %v, want 142010 (sidechain skipped)", n, mt, err)
	}

	home = session(t, dir, map[string][]byte{"a.jsonl": fixture(t, "no_assistant.jsonl")}, nil)
	if n, _, err := Tokens(home, dir); n != 0 || err != nil {
		t.Errorf("no assistant line: %d %v", n, err)
	}

	n, mt, err = Tokens(t.TempDir(), dir)
	if n != 0 || !mt.IsZero() || err != nil {
		t.Errorf("missing dir: %d %v %v", n, mt, err)
	}
}

func TestTokensNewestFile(t *testing.T) {
	const dir = "/w/s"
	line := func(n string) []byte {
		return []byte(`{"type":"assistant","message":{"usage":{"input_tokens":` + n + `}}}` + "\n")
	}
	now := time.Now()
	home := session(t, dir,
		map[string][]byte{"old.jsonl": line("5"), "new.jsonl": line("7")},
		map[string]time.Time{"old.jsonl": now.Add(-time.Hour), "new.jsonl": now})
	n, mt, err := Tokens(home, dir)
	if n != 7 || err != nil || !mt.Equal(now.Truncate(time.Nanosecond)) && mt.Sub(now).Abs() > time.Second {
		t.Errorf("got %d %v %v, want the newest file's 7", n, mt, err)
	}
}

// A line that starts before the 512 KiB window must be dropped, not parsed from its middle.
func TestTokensBoundary(t *testing.T) {
	const dir = "/w/b"
	good := `{"type":"assistant","message":{"usage":{"input_tokens":3}}}` + "\n"
	cut := `{"type":"assistant","message":{"usage":{"input_tokens":99}},"pad":"` + strings.Repeat("x", 600<<10) + `"}` + "\n"
	home := session(t, dir, map[string][]byte{"a.jsonl": []byte(good + cut)}, nil)
	// the last line is longer than the window, so only its tail is read: it must be dropped,
	// leaving nothing in the window to parse
	if n, _, err := Tokens(home, dir); n != 0 || err != nil {
		t.Errorf("got %d %v, want 0 (partial line dropped)", n, err)
	}
	short := `{"type":"assistant","message":{"usage":{"input_tokens":4}}}` + "\n"
	home = session(t, dir, map[string][]byte{"a.jsonl": []byte(cut + short)}, nil)
	if n, _, err := Tokens(home, dir); n != 4 || err != nil {
		t.Errorf("got %d %v, want 4 (last whole line)", n, err)
	}
}
