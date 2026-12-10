// Package skills holds the Claude Code skills plandeck's actions call.
package skills

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// FS holds <name>/SKILL.md for each skill.
//
//go:embed */SKILL.md
var FS embed.FS

// Dir is where Claude Code reads user skills.
func Dir() (string, error) {
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		return filepath.Join(d, "skills"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".claude", "skills"), nil
}

// State is how an installed skill compares to plandeck's copy.
type State int

const (
	Missing State = iota
	Same
	Differs
)

// Skill is one embedded skill and the state of its installed copy.
type Skill struct {
	Path  string // the installed SKILL.md
	Data  []byte // plandeck's copy
	State State
	Err   error // reading the installed file failed for a reason other than it being absent
}

// Check compares each <name>/SKILL.md in src with its copy under dest.
func Check(src fs.FS, dest string) ([]Skill, error) {
	files, err := fs.Glob(src, "*/SKILL.md")
	if err != nil {
		return nil, err
	}
	out := make([]Skill, 0, len(files))
	for _, f := range files {
		b, err := fs.ReadFile(src, f)
		if err != nil {
			return nil, err
		}
		s := Skill{Path: filepath.Join(dest, filepath.FromSlash(f)), Data: b}
		old, err := os.ReadFile(s.Path)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			s.State = Missing
			if _, lerr := os.Lstat(s.Path); lerr == nil { // a dangling symlink: writing would fail or land elsewhere
				s.Err = fmt.Errorf("%s is a dangling symlink", s.Path)
			}
		case err != nil:
			s.Err = err
		case bytes.Equal(old, b):
			s.State = Same
		default:
			s.State = Differs
		}
		out = append(out, s)
	}
	return out, nil
}

// AnyMissing reports whether a skill is not installed. A differing one is not counted:
// it may be the user's own edit, and only -f could clear the hint. Errors count as no.
func AnyMissing(src fs.FS, dest string) bool {
	ss, err := Check(src, dest)
	if err != nil {
		return false
	}
	for _, s := range ss {
		if s.State == Missing && s.Err == nil {
			return true
		}
	}
	return false
}
