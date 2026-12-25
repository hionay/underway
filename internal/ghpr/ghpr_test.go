package ghpr

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hionay/underway/internal/run"
)

func TestFetch(t *testing.T) {
	cases := []struct {
		name, out string
		want      PR
	}{
		{"review", `{"state":"OPEN","reviewDecision":"CHANGES_REQUESTED","statusCheckRollup":[{"__typename":"CheckRun","status":"COMPLETED","conclusion":"SUCCESS"}]}`, PR{"OPEN", "pass", "CHANGES_REQUESTED", ""}},
		{"fail", `{"state":"OPEN","statusCheckRollup":[{"__typename":"CheckRun","name":"a","status":"COMPLETED","conclusion":"FAILURE"},{"__typename":"CheckRun","name":"b","status":"COMPLETED","conclusion":"SUCCESS"}]}`, PR{"OPEN", "fail", "", ""}},
		{"fail beats pending", `{"state":"OPEN","statusCheckRollup":[{"__typename":"CheckRun","name":"a","status":"COMPLETED","conclusion":"FAILURE"},{"__typename":"CheckRun","name":"b","status":"QUEUED","conclusion":""}]}`, PR{"OPEN", "fail", "", ""}},
		{"pending", `{"state":"OPEN","statusCheckRollup":[{"__typename":"CheckRun","status":"IN_PROGRESS","conclusion":""}]}`, PR{"OPEN", "pending", "", ""}},
		{"cancelled", `{"state":"OPEN","statusCheckRollup":[{"__typename":"CheckRun","status":"COMPLETED","conclusion":"CANCELLED"}]}`, PR{"OPEN", "pass", "", ""}},
		{"status error", `{"state":"OPEN","statusCheckRollup":[{"__typename":"StatusContext","state":"ERROR"}]}`, PR{"OPEN", "fail", "", ""}},
		{"status pending", `{"state":"OPEN","statusCheckRollup":[{"__typename":"StatusContext","state":"PENDING"}]}`, PR{"OPEN", "pending", "", ""}},
		{"status success", `{"state":"MERGED","reviewDecision":"APPROVED","statusCheckRollup":[{"__typename":"StatusContext","state":"SUCCESS"}]}`, PR{"MERGED", "pass", "APPROVED", ""}},
		{"no checks", `{"state":"CLOSED","statusCheckRollup":[],"reviewDecision":""}`, PR{"CLOSED", "", "", ""}},
		{"not json", `not json`, PR{State: Unknown, Err: "gh returned no state"}},
	}
	for _, c := range cases {
		f := &run.Fake{Fn: func(string, []string) ([]byte, error) { return []byte(c.out), nil }}
		if got := Fetch(context.Background(), f, "o/r", "1"); got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
	f := &run.Fake{Fn: func(string, []string) ([]byte, error) { return nil, errors.New("gh failed") }}
	if got := Fetch(context.Background(), f, "o/r", "1"); got != (PR{State: Unknown, Err: "gh failed"}) {
		t.Errorf("error: got %+v", got)
	}
}

func TestFetchErr(t *testing.T) {
	fail := func(msg string) *run.Fake {
		return &run.Fake{Fn: func(string, []string) ([]byte, error) { return nil, errors.New(msg) }}
	}
	long := "gh: " + strings.Repeat("x", 100)
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	expired, cancel2 := context.WithTimeout(context.Background(), 0)
	defer cancel2()
	for _, c := range []struct {
		name string
		ctx  context.Context
		r    *run.Fake
		repo string
		want string
	}{
		{"auth", context.Background(), fail("gh: HTTP 401: Bad credentials\nTry gh auth login"), "o/r", "gh: HTTP 401: Bad credentials"},
		{"no repo", context.Background(), fail("x"), "", "no repo in front matter"},
		{"bad json", context.Background(), &run.Fake{Fn: func(string, []string) ([]byte, error) { return []byte("{}"), nil }}, "o/r", "gh returned no state"},
		{"timeout", expired, fail("signal: killed"), "o/r", "gh timed out after 15s"},
		{"cancelled", cancelled, fail("signal: killed"), "o/r", "gh fetch cancelled"},
		{"long", context.Background(), fail(long), "o/r", long[:79] + "…"},
	} {
		got := Fetch(c.ctx, c.r, c.repo, "1")
		if got.State != Unknown || got.Err != c.want {
			t.Errorf("%s: got %+v, want Err %q", c.name, got, c.want)
		}
	}
	if n := len([]rune(firstLine(long))); n != 80 {
		t.Errorf("cut to %d runes", n)
	}
}

func TestFetchRepo(t *testing.T) {
	f := &run.Fake{Fn: func(string, []string) ([]byte, error) { return []byte(`{"state":"OPEN"}`), nil }}
	ctx := context.Background()
	Fetch(ctx, f, "o/r", "o/a#4")
	Fetch(ctx, f, "", "o/b#5") // repo comes from the ref
	Fetch(ctx, f, "o/r", "#6") // no repo in the ref: the plan's
	if got := Fetch(ctx, f, "", "4"); got.State != Unknown {
		t.Errorf("no repo: got %+v", got)
	}
	want := []string{
		"gh pr view 4 -R o/a --json state,statusCheckRollup,reviewDecision",
		"gh pr view 5 -R o/b --json state,statusCheckRollup,reviewDecision",
		"gh pr view 6 -R o/r --json state,statusCheckRollup,reviewDecision",
	}
	if got := f.Calls(); !slices.Equal(got, want) {
		t.Errorf("calls %q", got)
	}
}

// Waiting behind other fetches is not gh being slow: the timeout starts with gh's own run.
func TestFetchTimeoutAfterSlot(t *testing.T) {
	old := limit
	defer func() { limit = old }()
	synctest.Test(t, func(t *testing.T) {
		limit = make(chan struct{}, 1)
		limit <- struct{}{}
		go func() {
			time.Sleep(2 * timeout)
			<-limit
		}()
		f := &run.Fake{Fn: func(string, []string) ([]byte, error) { return []byte(`{"state":"OPEN"}`), nil }}
		if got := Fetch(t.Context(), f, "o/r", "1"); got.State != "OPEN" {
			t.Errorf("got %+v", got)
		}
	})
}

func TestOpen(t *testing.T) {
	for _, c := range []struct{ repo, pr, want string }{
		{"o/r", "1", "gh pr view 1 -R o/r --web"},
		{"o/r", "x/y#7", "gh pr view 7 -R x/y --web"},
		{"", "x/y#7", "gh pr view 7 -R x/y --web"},
	} {
		f := &run.Fake{Fn: func(string, []string) ([]byte, error) { return nil, nil }}
		if err := Open(context.Background(), f, c.repo, c.pr); err != nil {
			t.Fatal(err)
		}
		if got := f.Calls(); !slices.Equal(got, []string{c.want}) {
			t.Errorf("%s %s: got %q", c.repo, c.pr, got)
		}
	}
	f := &run.Fake{Fn: func(string, []string) ([]byte, error) { return nil, errors.New("gh failed") }}
	if err := Open(context.Background(), f, "", "1"); err == nil || err.Error() != "no repo in front matter" || len(f.Calls()) != 0 {
		t.Errorf("no repo: %v %q", err, f.Calls())
	}
	if err := Open(context.Background(), f, "o/r", "1"); err == nil || err.Error() != "gh failed" {
		t.Errorf("gh error: %v", err)
	}
}

// gh pr view lists superseded runs too: a failed one next to another run of the same check asks
// gh pr checks, which keeps the newest run per event.
func TestFetchSupersededRun(t *testing.T) {
	const old = `{"__typename":"CheckRun","name":"test","workflowName":"CI","status":"COMPLETED","conclusion":"FAILURE"}`
	const rerun = `{"__typename":"CheckRun","name":"test","workflowName":"CI","status":"COMPLETED","conclusion":"SUCCESS"}`
	const lint = `{"__typename":"CheckRun","name":"lint","workflowName":"CI","status":"COMPLETED","conclusion":"FAILURE"}`
	const other = `{"__typename":"CheckRun","name":"test","workflowName":"Nightly","status":"COMPLETED","conclusion":"SUCCESS"}`
	for _, c := range []struct {
		name, state, runs, checks string
		err                       error
		want                      string
		calls                     int
	}{
		{"passed since", "OPEN", old + "," + rerun, `[{"bucket":"pass"},{"bucket":"skipping"},{"bucket":"cancel"}]`, nil, "pass", 2},
		{"running again", "OPEN", old + "," + rerun, `[{"bucket":"pass"},{"bucket":"pending"}]`, nil, "pending", 2},
		{"failed for another event", "OPEN", old + "," + rerun, `[{"bucket":"fail"},{"bucket":"pending"}]`, nil, "fail", 2},
		{"gh pr checks fails", "OPEN", old + "," + rerun, "", errors.New("gh failed\nmore"), "", 2},
		{"empty answer", "OPEN", old + "," + rerun, "[]", nil, "", 2},
		{"single run", "OPEN", lint + "," + rerun, "", nil, "fail", 1},
		{"failed with no other run", "OPEN", lint + "," + old + "," + rerun, "", nil, "fail", 1},
		{"same name in another workflow", "OPEN", old + "," + other, "", nil, "fail", 1},
		{"merged", "MERGED", old + "," + rerun, "", nil, "fail", 1},
	} {
		f := &run.Fake{Fn: func(_ string, args []string) ([]byte, error) {
			if args[1] == "checks" {
				return []byte(c.checks), c.err
			}
			return []byte(`{"state":"` + c.state + `","statusCheckRollup":[` + c.runs + `]}`), nil
		}}
		if got := Fetch(context.Background(), f, "o/r", "1"); c.want != "" && (got.Checks != c.want || got.State != c.state) {
			t.Errorf("%s: got %+v, want checks %q", c.name, got, c.want)
		} else if c.want == "" && (got.State != Unknown || !strings.HasPrefix(got.Err, "gh ") || strings.Contains(got.Err, "\n")) {
			t.Errorf("%s: got %+v, want Unknown with gh's reason: the last good state must stay", c.name, got)
		}
		calls := f.Calls()
		if len(calls) != c.calls || (c.calls == 2 && calls[1] != "gh pr checks 1 -R o/r --json bucket") {
			t.Errorf("%s: calls %q", c.name, calls)
		}
	}
}
