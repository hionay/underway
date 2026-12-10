package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// skillsDir is where Claude Code reads user skills.
func skillsDir() (string, error) {
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		return filepath.Join(d, "skills"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".claude", "skills"), nil
}

// installSkills copies each <name>/SKILL.md in src to dest. A file that exists
// and differs is kept unless -f: it may be the user's own edit, or a symlink into dotfiles.
func installSkills(w io.Writer, src fs.FS, dest string, args []string) error {
	force := false
	for _, a := range args {
		if a != "-f" {
			return errors.New("usage: plandeck install-skills [-f]")
		}
		force = true
	}
	files, err := fs.Glob(src, "*/SKILL.md")
	if err != nil {
		return err
	}
	kept := 0
	for _, f := range files {
		b, err := fs.ReadFile(src, f)
		if err != nil {
			return err
		}
		path := filepath.Join(dest, filepath.FromSlash(f))
		old, err := os.ReadFile(path)
		switch {
		case err == nil && bytes.Equal(old, b):
			fmt.Fprintln(w, "same ", path)
			continue
		case err == nil && !force:
			fmt.Fprintln(w, "kept ", path, "(yours differs)")
			kept++
			continue
		case err != nil && !errors.Is(err, fs.ErrNotExist):
			return err
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, b, 0o644); err != nil {
			return err
		}
		fmt.Fprintln(w, "wrote", path)
	}
	if kept > 0 {
		return fmt.Errorf("kept %d skill(s) that differ from plandeck's; -f overwrites them", kept)
	}
	return nil
}
