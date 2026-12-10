package panes

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/hionay/plandeck/internal/run"
)

func env(t *testing.T, rexBlock, tmux string) {
	t.Helper()
	t.Setenv("REX_BLOCK", rexBlock)
	t.Setenv("TMUX", tmux)
	t.Setenv("TMUX_PANE", "%1")
}

func fake(out string) *run.Fake {
	return &run.Fake{Fn: func(string, []string) ([]byte, error) { return []byte(out), nil }}
}

func want(t *testing.T, r *run.Fake, calls ...string) {
	t.Helper()
	if got := r.Calls(); !reflect.DeepEqual(got, calls) {
		t.Errorf("calls:\n got %q\nwant %q", got, calls)
	}
}

func TestBackend(t *testing.T) {
	ctx := context.Background()
	env(t, "block:me", "/tmp/t,1,0")
	r := fake("")
	if err := Close(ctx, r, "x"); err != nil {
		t.Fatal(err)
	}
	want(t, r, "rex block close x")

	env(t, "", "/tmp/t,1,0")
	r = fake("")
	if err := Close(ctx, r, "x"); err != nil {
		t.Fatal(err)
	}
	want(t, r, "tmux kill-pane -t x")

	env(t, "", "")
	r = fake("")
	if Available() {
		t.Error("Available with no backend")
	}
	if err := Close(ctx, r, "x"); err == nil || !strings.Contains(err.Error(), "no pane backend") {
		t.Errorf("got %v", err)
	}
	want(t, r)
}

func TestTmuxSplit(t *testing.T) {
	env(t, "", "/tmp/t,1,0")
	r := fake("%7\n")
	if err := Split(context.Background(), r, "/w", "proj/s", []string{"claude", "x"}); err != nil {
		t.Fatal(err)
	}
	want(t, r,
		"tmux split-window -h -t %1 -P -F #{pane_id} -c /w -- sh -c "+holdOnFail+" sh claude x",
		"tmux set-option -p -t %7 @plandeck_label proj/s")
}

func TestTmuxBlocks(t *testing.T) {
	env(t, "", "/tmp/t,1,0")
	r := fake("%1\t\n%7\tproj/s\n%9\tproj/s:review\n")
	got, err := Blocks(context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	if w := map[string]string{"proj/s": "%7", "proj/s:review": "%9"}; !reflect.DeepEqual(got, w) {
		t.Errorf("got %v, want %v", got, w)
	}
	want(t, r, "tmux list-panes -a -F #{pane_id}\t#{@plandeck_label}")
}

func TestTmuxSend(t *testing.T) {
	env(t, "", "/tmp/t,1,0")
	r := fake("")
	if err := Send(context.Background(), r, "%7", "hi there"); err != nil {
		t.Fatal(err)
	}
	want(t, r, "tmux set-buffer -b plandeck -- hi there", "tmux paste-buffer -p -d -b plandeck -t %7", "tmux send-keys -t %7 Enter")
}

func TestTmuxFocusCaptureClose(t *testing.T) {
	ctx := context.Background()
	env(t, "", "/tmp/t,1,0")
	r := fake("")
	if err := Focus(ctx, r, "%7"); err != nil {
		t.Fatal(err)
	}
	want(t, r, "tmux select-window -t %7", "tmux select-pane -t %7")

	r = fake("a\nb\n\n\n")
	out, err := Capture(ctx, r, "%7")
	if err != nil || out != "a\nb\n" {
		t.Errorf("got %q, %v", out, err)
	}
	want(t, r, "tmux capture-pane -p -t %7")

	r = fake("")
	if err := Close(ctx, r, "%7"); err != nil {
		t.Fatal(err)
	}
	want(t, r, "tmux kill-pane -t %7")
}
