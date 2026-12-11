package main

import (
	"context"
	"errors"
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
	want := `active   alpha/active.md #1:MERGED #2:MERGED  <- all merged
active   beta/listrepo.md #o/a#4:?
done     beta/done.md #3:?
draft    alpha/nofront.md
draft    beta/nullstatus.md
draft    beta/unclosed.md
invalid  alpha/broken.md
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
