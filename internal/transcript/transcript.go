// Package transcript reads how much context a Claude session uses from its transcript file.
package transcript

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// tail is how much of the file's end Tokens reads: transcripts reach many MB and the last turn is at the end.
const tail = 512 << 10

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

// Latest is the newest transcript of the session that ran in dir and its mtime; "" if there is none.
// It is a stat per file, so callers can skip reading an unchanged transcript.
func Latest(home, dir string) (string, time.Time) {
	files, _ := filepath.Glob(filepath.Join(home, ".claude", "projects", Escape(dir), "*.jsonl"))
	var newest string
	var mtime time.Time
	for _, f := range files {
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
	off := max(fi.Size()-tail, 0)
	if off > 0 {
		off-- // one byte early, so a line that starts exactly at the window is whole
	}
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return 0, err
	}
	b, err := io.ReadAll(f)
	if err != nil {
		return 0, err
	}
	lines := bytes.Split(b, []byte("\n"))
	if off > 0 {
		lines = lines[1:] // the first line is cut at the boundary, or is the empty rest of the byte read early
	}
	for i := len(lines) - 1; i >= 0; i-- {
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
		if json.Unmarshal(lines[i], &v) != nil || v.Type != "assistant" || v.IsSidechain {
			continue
		}
		u := v.Message.Usage
		if n := u.In + u.Create + u.Read; n > 0 { // synthetic turns (an interrupt, an API error) carry no usage
			return n, nil
		}
	}
	return 0, nil
}
