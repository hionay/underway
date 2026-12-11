package main

import (
	"io"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/hionay/underway/skills"
)

func TestInstallSkills(t *testing.T) {
	src := fstest.MapFS{
		"a/SKILL.md": {Data: []byte("a")},
		"b/SKILL.md": {Data: []byte("b")},
		"c/SKILL.md": {Data: []byte("c")},
	}
	dest := t.TempDir()
	write := func(name, s string) {
		t.Helper()
		p := filepath.Join(dest, name, "SKILL.md")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(dest, name, "SKILL.md"))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	write("b", "b")    // identical
	write("c", "mine") // user's edit

	if err := installSkills(io.Discard, src, dest, nil); err == nil {
		t.Fatal("want an error for the kept skill")
	}
	if read("a") != "a" || read("b") != "b" || read("c") != "mine" {
		t.Fatalf("without -f: a=%q b=%q c=%q", read("a"), read("b"), read("c"))
	}
	if err := installSkills(io.Discard, src, dest, []string{"-f"}); err != nil {
		t.Fatal(err)
	}
	if read("c") != "c" {
		t.Fatalf("with -f: c=%q", read("c"))
	}
	if err := installSkills(io.Discard, src, dest, []string{"-x"}); err == nil {
		t.Fatal("want a usage error")
	}
}

func TestSkillsDir(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", "/x/cfg")
	if got, _ := skills.Dir(); got != "/x/cfg/skills" {
		t.Errorf("with CLAUDE_CONFIG_DIR: %q", got)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("HOME", "/x/home")
	if got, _ := skills.Dir(); got != "/x/home/.claude/skills" {
		t.Errorf("without: %q", got)
	}
}

// A dangling symlink fails the command before any skill is written.
func TestInstallSkillsChecksFirst(t *testing.T) {
	src := fstest.MapFS{"a/SKILL.md": {Data: []byte("a")}, "b/SKILL.md": {Data: []byte("b")}}
	dest := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dest, "b"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dest, "nowhere"), filepath.Join(dest, "b", "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	if err := installSkills(io.Discard, src, dest, []string{"-f"}); err == nil {
		t.Fatal("want an error for the dangling symlink")
	}
	if _, err := os.Stat(filepath.Join(dest, "a", "SKILL.md")); err == nil {
		t.Error("a was written before the check failed")
	}
}

// The actions' default prompts call these skills; each must be embedded.
func TestEmbeddedSkills(t *testing.T) {
	for _, name := range []string{"plan-implement", "plan-write", "plan-retro"} {
		if _, err := skills.FS.Open(name + "/SKILL.md"); err != nil {
			t.Error(err)
		}
	}
}
