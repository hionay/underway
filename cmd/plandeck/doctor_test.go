package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/hionay/plandeck/internal/run"
)

func TestDoctor(t *testing.T) {
	src := fstest.MapFS{"a/SKILL.md": {Data: []byte("a")}}
	dest := t.TempDir()
	cfg := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(cfg, []byte("[projects]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	missing := map[string]bool{}
	r := &run.Fake{Fn: func(name string, _ []string) ([]byte, error) {
		if missing[name] {
			return nil, errors.New("not found")
		}
		return nil, nil
	}}
	var out bytes.Buffer

	// skill missing, everything else fine
	err := doctor(context.Background(), &out, r, src, dest, cfg)
	if err == nil || !strings.Contains(out.String(), "FAIL  skills") || strings.Contains(out.String(), "FAIL  git") {
		t.Fatalf("err=%v out:\n%s", err, out.String())
	}

	// all good
	if err := installSkills(&out, src, dest, nil); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := doctor(context.Background(), &out, r, src, dest, cfg); err != nil || strings.Contains(out.String(), "FAIL") {
		t.Fatalf("err=%v out:\n%s", err, out.String())
	}

	// a differing skill fails doctor
	if err := os.WriteFile(filepath.Join(dest, "a", "SKILL.md"), []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := doctor(context.Background(), &out, r, src, dest, cfg); err == nil || !strings.Contains(out.String(), "out of date: a") {
		t.Fatalf("differs: err=%v out:\n%s", err, out.String())
	}
	if err := installSkills(io.Discard, src, dest, []string{"-f"}); err != nil {
		t.Fatal(err)
	}

	// a bad config fails
	bad := filepath.Join(t.TempDir(), "bad.toml")
	if err := os.WriteFile(bad, []byte("[projects\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := doctor(context.Background(), &out, r, src, dest, bad); err == nil || !strings.Contains(out.String(), "FAIL  config") {
		t.Fatalf("bad config: err=%v out:\n%s", err, out.String())
	}

	// no config: ok, and doctor does not create it
	none := filepath.Join(t.TempDir(), "none.toml")
	out.Reset()
	if err := doctor(context.Background(), &out, r, src, dest, none); err != nil {
		t.Fatalf("no config: err=%v out:\n%s", err, out.String())
	}
	if _, err := os.Stat(none); err == nil {
		t.Error("doctor created the config")
	}

	// gh failing is named with its fix
	missing["gh"] = true
	out.Reset()
	if err := doctor(context.Background(), &out, r, src, dest, cfg); err == nil || !strings.Contains(out.String(), "gh auth login") {
		t.Fatalf("err=%v out:\n%s", err, out.String())
	}
	delete(missing, "gh")

	// either rex or tmux is enough for panes; neither fails
	missing["tmux"] = true
	out.Reset()
	if err := doctor(context.Background(), &out, r, src, dest, cfg); err != nil {
		t.Fatalf("rex only: err=%v out:\n%s", err, out.String())
	}
	delete(missing, "tmux")
	missing["rex"] = true
	out.Reset()
	if err := doctor(context.Background(), &out, r, src, dest, cfg); err != nil {
		t.Fatalf("tmux only: err=%v out:\n%s", err, out.String())
	}
	missing["tmux"] = true
	out.Reset()
	if err := doctor(context.Background(), &out, r, src, dest, cfg); err == nil || !strings.Contains(out.String(), "FAIL  rex or tmux") {
		t.Fatalf("no panes: err=%v out:\n%s", err, out.String())
	}
}
