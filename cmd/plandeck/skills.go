package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/hionay/plandeck/skills"
)

// installSkills copies each <name>/SKILL.md in src to dest. A file that exists
// and differs is kept unless -f: it may be the user's own edit, or a symlink into dotfiles.
// Every target is read before the first write, so an unreadable one fails the command with nothing written.
func installSkills(w io.Writer, src fs.FS, dest string, args []string) error {
	force := false
	for _, a := range args {
		if a != "-f" {
			return errors.New("usage: plandeck install-skills [-f]")
		}
		force = true
	}
	ss, err := skills.Check(src, dest)
	if err != nil {
		return err
	}
	for _, s := range ss {
		if s.Err != nil {
			return s.Err
		}
	}
	kept := 0
	for _, s := range ss {
		switch {
		case s.State == skills.Same:
			fmt.Fprintln(w, "same ", s.Path)
			continue
		case s.State == skills.Differs && !force:
			fmt.Fprintln(w, "kept ", s.Path, "(yours differs)")
			kept++
			continue
		}
		if err := os.MkdirAll(filepath.Dir(s.Path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(s.Path, s.Data, 0o644); err != nil {
			return err
		}
		fmt.Fprintln(w, "wrote", s.Path)
	}
	if kept > 0 {
		return fmt.Errorf("kept %d skill(s) that differ from plandeck's; -f overwrites them", kept)
	}
	return nil
}
