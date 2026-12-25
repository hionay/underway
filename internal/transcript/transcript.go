// Package transcript reads how much context a Claude session uses from its transcript file.
package transcript

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// tail is how much of the file's end Tokens reads: transcripts reach many MB and the last turn is at the end.
const tail = 512 << 10

// maxTail caps how far the window grows for a very long last line.
const maxTail = 8 << 20

// Escape turns a working directory into the name of its transcript folder: every rune
// outside [A-Za-z0-9-] becomes "-". "/a/.claude/x" is "-a--claude-x".
func Escape(path string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' {
			return r
		}
		return '-'
	}, path)
}

// Tokens returns the context size of the last main-thread assistant turn in the newest
// transcript of the session that ran in dir, and that file's mtime. A missing folder,
// no transcript or no assistant turn in the last 512 KiB is 0, the zero time and nil.
func Tokens(home, dir string) (int, time.Time, error) {
	path, mtime := Latest(home, dir)
	if path == "" {
		return 0, time.Time{}, nil
	}
	n, err := fromFile(path)
	return n, mtime, err
}

// configDir is where Claude Code keeps its files, projects/ among them.
func configDir(home string) string {
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		return d
	}
	return filepath.Join(home, ".claude")
}

// actionID starts the session id of every Claude action in its own pane ("underw" in hex).
const actionID = "756e6465-7277-"

// ActionID is a new session id (a version 4 UUID) for a Claude action in its own pane. It names
// the transcript, so Latest can tell an action in the plan's worktree from the plan's session,
// also after a restart.
func ActionID() string {
	b := make([]byte, 10)
	_, _ = rand.Read(b) // never fails
	b[0], b[2] = b[0]&0x0f|0x40, b[2]&0x3f|0x80
	return fmt.Sprintf("%s%x-%x-%x", actionID, b[:2], b[2:4], b[4:])
}

// Latest is the newest transcript of the plan's session that ran in dir and its mtime; "" if there is
// none. Sessions with an ActionID are skipped.
// It is a stat per file, so callers can skip reading an unchanged transcript.
func Latest(home, dir string) (string, time.Time) {
	files, _ := filepath.Glob(filepath.Join(configDir(home), "projects", Escape(dir), "*.jsonl"))
	var newest string
	var mtime time.Time
	for _, f := range files {
		if strings.HasPrefix(filepath.Base(f), actionID) {
			continue
		}
		if fi, err := os.Stat(f); err == nil && fi.ModTime().After(mtime) {
			newest, mtime = f, fi.ModTime()
		}
	}
	return newest, mtime
}

// Read is the context size at the end of the transcript at path; see Tokens.
func Read(path string) (int, error) { return fromFile(path) }

func fromFile(path string) (int, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return 0, err
	}
	// A line longer than the window (a tool result with a big file or an image) leaves no whole
	// line in it, so the window doubles until it finds a turn, covers the file or hits maxTail.
	for win := int64(tail); ; win *= 2 {
		n, whole, err := scan(f, fi.Size(), win)
		if err != nil || n > 0 || whole || win >= maxTail {
			return n, err
		}
	}
}

// scan returns the size of the last real main-thread assistant turn in the last win bytes of f.
// whole says the window held the whole file, so a larger one finds nothing more.
func scan(f *os.File, size, win int64) (n int, whole bool, err error) {
	off := max(size-win, 0)
	if off > 0 {
		off-- // one byte early, so a line that starts exactly at the window is whole
	}
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return 0, false, err
	}
	b, err := io.ReadAll(f)
	if err != nil {
		return 0, false, err
	}
	lines := bytes.Split(b, []byte("\n"))
	if off > 0 {
		lines = lines[1:] // the first line is cut at the boundary, or is the empty rest of the byte read early
	}
	for _, line := range slices.Backward(lines) {
		var v struct {
			Type        string `json:"type"`
			IsSidechain bool   `json:"isSidechain"`
			Message     struct {
				Usage struct {
					In     int `json:"input_tokens"`
					Create int `json:"cache_creation_input_tokens"`
					Read   int `json:"cache_read_input_tokens"`
				} `json:"usage"`
			} `json:"message"`
		}
		if json.Unmarshal(line, &v) != nil || v.Type != "assistant" || v.IsSidechain {
			continue
		}
		u := v.Message.Usage
		if n := u.In + u.Create + u.Read; n > 0 { // synthetic turns (an interrupt, an API error) carry no usage
			return n, off == 0, nil
		}
	}
	return 0, off == 0, nil
}
