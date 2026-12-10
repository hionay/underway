package main

import (
	"io"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/hionay/plandeck/skills"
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

// The actions' default prompts call these skills; each must be embedded.
func TestEmbeddedSkills(t *testing.T) {
	for _, name := range []string{"plan-implement", "plan-write", "plan-retro"} {
		if _, err := skills.FS.Open(name + "/SKILL.md"); err != nil {
			t.Error(err)
		}
	}
}
