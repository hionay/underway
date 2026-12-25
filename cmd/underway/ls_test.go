package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hionay/underway/internal/run"
)

func TestLs(t *testing.T) {
	f := &run.Fake{Fn: func(name string, args []string) ([]byte, error) {
		switch args[2] { // gh pr view <n> ...
		case "1", "2":
			return []byte(`{"state":"MERGED","statusCheckRollup":[],"reviewDecision":""}`), nil
		}
		return nil, errors.New("gh failed")
	}}
	var b strings.Builder
	if err := ls(context.Background(), &b, f, "../../testdata/plans", []string{"-a"}); err != nil {
		t.Fatal(err)
	}
	// Expected `underway ls -a` output for testdata/plans with those gh answers.
	want := `active   alpha/active.md #1:MERGED #2:MERGED  <- finish
active   beta/listrepo.md #o/a#4:?
done     beta/done.md #3:?
draft    alpha/nofront.md
draft    beta/nullstatus.md
draft    beta/unclosed.md
invalid  alpha/broken.md  <- fix front matter
`
	if b.String() != want {
		t.Errorf("got\n%s\nwant\n%s", b.String(), want)
	}
	calls := f.Calls()
	slices.Sort(calls)
	wantCalls := []string{
		"gh pr view 1 -R o/r --json state,statusCheckRollup,reviewDecision",
		"gh pr view 2 -R o/r --json state,statusCheckRollup,reviewDecision",
		"gh pr view 3 -R o/r --json state,statusCheckRollup,reviewDecision",
		"gh pr view 4 -R o/a --json state,statusCheckRollup,reviewDecision",
	} // listrepo has no scalar repo, but its ref names one
	if !slices.Equal(calls, wantCalls) {
		t.Errorf("calls %q", calls)
	}
}

func TestLsJSON(t *testing.T) {
	f := &run.Fake{Fn: func(name string, args []string) ([]byte, error) {
		switch args[2] {
		case "1", "2":
			return []byte(`{"state":"MERGED","statusCheckRollup":[],"reviewDecision":""}`), nil
		}
		return nil, errors.New("gh failed")
	}}
	var b strings.Builder
	if err := ls(context.Background(), &b, f, "../../testdata/plans", []string{"--json", "-a"}); err != nil {
		t.Fatal(err)
	}
	var got []lsPlan
	if err := json.Unmarshal([]byte(b.String()), &got); err != nil {
		t.Fatal(err)
	}
	var rels []string
	for _, p := range got {
		rels = append(rels, p.Rel)
	}
	if !slices.IsSorted(rels) || len(rels) != 7 {
		t.Errorf("rels %q", rels)
	}
	a := got[0]
	if a.Rel != "alpha/active.md" || a.Project != "alpha" || a.Slug != "active" || a.Status != "active" || a.Need != "finish" || !filepath.IsAbs(a.Path) {
		t.Errorf("first %+v", a)
	}
	if len(a.PRs) != 2 || a.PRs[0] != (lsPR{PR: "1", State: "MERGED"}) {
		t.Errorf("prs %+v", a.PRs)
	}
	if strings.Count(b.String(), `"error"`) != 2 { // only the two failing PRs have one
		t.Errorf("error field count in:\n%s", b.String())
	}
	var listrepo lsPlan
	for _, p := range got {
		if p.Rel == "beta/listrepo.md" {
			listrepo = p
		}
	}
	if len(listrepo.PRs) != 1 || listrepo.PRs[0].State != "?" || listrepo.PRs[0].Error != "gh failed" {
		t.Errorf("failing PR %+v", listrepo.PRs)
	}
	if a.BlockedBy == nil {
		t.Error("blocked_by must be [] not null")
	}
}

// TestLsBlocked: a done blocker counts although ls does not list it; a missing one blocks.
func TestLsBlocked(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "p"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, front := range map[string]string{
		"first":   "status: done",
		"after":   "status: ready\nblocked_by: [first]",
		"missing": "status: ready\nblocked_by: [nope]",
	} {
		if err := os.WriteFile(filepath.Join(root, "p", name+".md"), []byte("---\n"+front+"\n---\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var b strings.Builder
	if err := ls(context.Background(), &b, &run.Fake{}, root, nil); err != nil {
		t.Fatal(err)
	}
	if want := "ready    p/after.md  <- run\nready    p/missing.md\n"; b.String() != want {
		t.Errorf("got %q, want %q", b.String(), want)
	}
}

func TestLsJSONEmpty(t *testing.T) {
	var b strings.Builder
	if err := ls(context.Background(), &b, &run.Fake{}, t.TempDir(), []string{"--json"}); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(b.String()) != "[]" {
		t.Errorf("got %q", b.String())
	}
}

func TestLsUnknownFlag(t *testing.T) {
	var b strings.Builder
	err := ls(context.Background(), &b, &run.Fake{}, "../../testdata/plans", []string{"--bogus"})
	if err == nil || !strings.Contains(err.Error(), `unknown flag "--bogus"`) || !strings.Contains(err.Error(), "usage:") {
		t.Errorf("err %v", err)
	}
	if b.Len() != 0 {
		t.Errorf("printed %q", b.String())
	}
}
