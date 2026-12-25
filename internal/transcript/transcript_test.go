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
	t.Setenv("CLAUDE_CONFIG_DIR", "")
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

// A last line longer than the 512 KiB window must not hide the turn before it: the window grows.
func TestTokensLongLastLine(t *testing.T) {
	const dir = "/w/b"
	good := `{"type":"assistant","message":{"usage":{"input_tokens":3}}}` + "\n"
	big := func(n int) string { return `{"type":"user","pad":"` + strings.Repeat("x", n) + `"}` + "\n" }
	home := session(t, dir, map[string][]byte{"a.jsonl": []byte(good + big(600<<10))}, nil)
	if n, _, err := Tokens(home, dir); n != 3 || err != nil {
		t.Errorf("600 KiB last line: got %d %v, want 3", n, err)
	}
	home = session(t, dir, map[string][]byte{"a.jsonl": []byte(good + big(maxTail+1<<20))}, nil)
	if n, _, err := Tokens(home, dir); n != 0 || err != nil {
		t.Errorf("past the cap: got %d %v, want 0 (unknown)", n, err)
	}
	// a partial line at the window's start is never parsed as a turn
	cut := `{"type":"assistant","message":{"usage":{"input_tokens":99}},"pad":"` + strings.Repeat("x", 600<<10) + `"}` + "\n"
	short := `{"type":"assistant","message":{"usage":{"input_tokens":4}}}` + "\n"
	home = session(t, dir, map[string][]byte{"a.jsonl": []byte(cut + short)}, nil)
	if n, _, err := Tokens(home, dir); n != 4 || err != nil {
		t.Errorf("got %d %v, want 4 (last whole line)", n, err)
	}
}

// A synthetic turn (usage all zero) after the real one must not hide the size.
func TestTokensSkipsSynthetic(t *testing.T) {
	const dir = "/w/syn"
	real := `{"type":"assistant","message":{"usage":{"input_tokens":1,"cache_read_input_tokens":155000}}}` + "\n"
	syn := `{"type":"assistant","message":{"model":"<synthetic>","usage":{"input_tokens":0,"output_tokens":0}}}` + "\n"
	home := session(t, dir, map[string][]byte{"a.jsonl": []byte(real + syn)}, nil)
	if n, _, err := Tokens(home, dir); n != 155001 || err != nil {
		t.Errorf("got %d %v, want 155001", n, err)
	}
}

// A line that starts exactly at the window start is whole and must be read.
func TestTokensLineAtWindowStart(t *testing.T) {
	const dir = "/w/edge"
	last := `{"type":"assistant","message":{"usage":{"input_tokens":8}}}` + "\n"
	pad := `{"type":"user","pad":"` + strings.Repeat("x", tail-len(last)-len(`{"type":"user","pad":""}`)-1) + `"}` + "\n"
	body := []byte("{\"type\":\"user\"}\n" + pad + last)
	if got := len(pad) + len(last); got != tail {
		t.Fatalf("setup: window is %d bytes, want %d", got, tail)
	}
	home := session(t, dir, map[string][]byte{"a.jsonl": body}, nil)
	if n, _, err := Tokens(home, dir); n != 8 || err != nil {
		t.Errorf("got %d %v, want 8", n, err)
	}
}

func TestLatestConfigDir(t *testing.T) {
	const dir = "/w/c"
	home := session(t, dir, map[string][]byte{"home.jsonl": []byte("{}\n")}, nil)
	other := session(t, dir, map[string][]byte{"other.jsonl": []byte("{}\n")}, nil)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(other, ".claude"))
	if got, _ := Latest(home, dir); filepath.Base(got) != "other.jsonl" {
		t.Errorf("got %q, want the transcript under CLAUDE_CONFIG_DIR", got)
	}
}

// A review in the plan's worktree writes to the same folder; the plan's own session is the one that counts.
func TestLatestSkipsActions(t *testing.T) {
	const dir = "/w/c"
	a, b := ActionID(), ActionID()
	if a == b {
		t.Fatalf("same id twice: %s", a)
	}
	now := time.Now()
	home := session(t, dir,
		map[string][]byte{"plan.jsonl": []byte("{}\n"), a + ".jsonl": []byte("{}\n")},
		map[string]time.Time{"plan.jsonl": now.Add(-time.Hour), a + ".jsonl": now})
	if got, _ := Latest(home, dir); filepath.Base(got) != "plan.jsonl" {
		t.Errorf("got %q, want the plan's session", got)
	}
}
