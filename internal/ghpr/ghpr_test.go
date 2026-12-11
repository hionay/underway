package ghpr

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/hionay/underway/internal/run"
)

func TestFetch(t *testing.T) {
	cases := []struct {
		name, out string
		want      PR
	}{
		{"review", `{"state":"OPEN","reviewDecision":"CHANGES_REQUESTED","statusCheckRollup":[{"__typename":"CheckRun","status":"COMPLETED","conclusion":"SUCCESS"}]}`, PR{"OPEN", "pass", "CHANGES_REQUESTED"}},
		{"fail", `{"state":"OPEN","statusCheckRollup":[{"__typename":"CheckRun","status":"COMPLETED","conclusion":"FAILURE"},{"__typename":"CheckRun","status":"COMPLETED","conclusion":"SUCCESS"}]}`, PR{"OPEN", "fail", ""}},
		{"fail beats pending", `{"state":"OPEN","statusCheckRollup":[{"__typename":"CheckRun","status":"COMPLETED","conclusion":"FAILURE"},{"__typename":"CheckRun","status":"QUEUED","conclusion":""}]}`, PR{"OPEN", "fail", ""}},
		{"pending", `{"state":"OPEN","statusCheckRollup":[{"__typename":"CheckRun","status":"IN_PROGRESS","conclusion":""}]}`, PR{"OPEN", "pending", ""}},
		{"cancelled", `{"state":"OPEN","statusCheckRollup":[{"__typename":"CheckRun","status":"COMPLETED","conclusion":"CANCELLED"}]}`, PR{"OPEN", "pass", ""}},
		{"status error", `{"state":"OPEN","statusCheckRollup":[{"__typename":"StatusContext","state":"ERROR"}]}`, PR{"OPEN", "fail", ""}},
		{"status pending", `{"state":"OPEN","statusCheckRollup":[{"__typename":"StatusContext","state":"PENDING"}]}`, PR{"OPEN", "pending", ""}},
		{"status success", `{"state":"MERGED","reviewDecision":"APPROVED","statusCheckRollup":[{"__typename":"StatusContext","state":"SUCCESS"}]}`, PR{"MERGED", "pass", "APPROVED"}},
		{"no checks", `{"state":"CLOSED","statusCheckRollup":[],"reviewDecision":""}`, PR{"CLOSED", "", ""}},
		{"not json", `not json`, PR{State: Unknown}},
	}
	for _, c := range cases {
		f := &run.Fake{Fn: func(string, []string) ([]byte, error) { return []byte(c.out), nil }}
		if got := Fetch(context.Background(), f, "o/r", "1"); got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
	f := &run.Fake{Fn: func(string, []string) ([]byte, error) { return nil, errors.New("gh failed") }}
	if got := Fetch(context.Background(), f, "o/r", "1"); got != (PR{State: Unknown}) {
		t.Errorf("error: got %+v", got)
	}
}

func TestFetchRepo(t *testing.T) {
	f := &run.Fake{Fn: func(string, []string) ([]byte, error) { return []byte(`{"state":"OPEN"}`), nil }}
	ctx := context.Background()
	Fetch(ctx, f, "o/r", "o/a#4")
	Fetch(ctx, f, "", "o/b#5") // repo comes from the ref
	if got := Fetch(ctx, f, "", "4"); got.State != Unknown {
		t.Errorf("no repo: got %+v", got)
	}
	want := []string{
		"gh pr view 4 -R o/a --json state,statusCheckRollup,reviewDecision",
		"gh pr view 5 -R o/b --json state,statusCheckRollup,reviewDecision",
	}
	if got := f.Calls(); !slices.Equal(got, want) {
		t.Errorf("calls %q", got)
	}
}
