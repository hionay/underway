package panes

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/hionay/underway/internal/run"
)

// TestRexFocusOtherTab: "rex block focus" exits 0 without the app showing another tab, so the
// app is asked to go there, and its refusal reaches the user with the tab's name.
func TestRexFocusOtherTab(t *testing.T) {
	const session = `{"session_id":"session:1","windows":[
		{"window_id":"window:a","label":"router","layers":[{"blocks":[{"block_id":"block:me"},{"block_id":"block:near"}]}]},
		{"window_id":"window:b","label":"widget-go","layers":[{"blocks":[{"block_id":"block:far"}]}]}]}`
	const goTo = "rex do session.select session_id=session:1 window_id=window:b"
	ctx := context.Background()
	env(t, "block:me", "")
	rex := func(refuse error) *run.Fake {
		return &run.Fake{Fn: func(_ string, args []string) ([]byte, error) {
			switch args[0] {
			case "session":
				return []byte(session), nil
			case "do":
				return nil, refuse
			}
			return nil, nil
		}}
	}

	r := rex(nil)
	if err := Focus(ctx, r, "block:near"); err != nil {
		t.Fatal(err)
	}
	want(t, r, "rex block focus block:near", "rex session inspect --json")

	r = rex(nil)
	if err := Focus(ctx, r, "block:far"); err != nil {
		t.Fatal(err)
	}
	want(t, r, "rex block focus block:far", "rex session inspect --json", goTo)

	r = rex(errors.New("rex: Turn on Remote Control"))
	err := Focus(ctx, r, "block:far")
	if err == nil || !strings.Contains(err.Error(), `tab "widget-go"`) || !strings.Contains(err.Error(), "Turn on Remote Control") {
		t.Errorf("got %v", err)
	}
}

// TestRexSplit: "rex split" has no best fit of its own, so underway picks the side from its pane's pixels.
func TestRexSplit(t *testing.T) {
	env(t, "block:me", "")
	for _, tc := range []struct {
		name, size string
		err        error
		side       string
	}{
		{"wide", `{"columns":160,"rows":60,"cell_width_px":19,"cell_height_px":46}`, nil, "right"},
		{"tall, though it has more columns than rows", `{"columns":80,"rows":60,"cell_width_px":19,"cell_height_px":46}`, nil, "below"},
		{"no cell size", `{"columns":80,"rows":60}`, nil, "right"},
		{"no size", "", errors.New("rex: unknown method"), "right"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &run.Fake{Fn: func(_ string, args []string) ([]byte, error) {
				if args[0] == "block" {
					return []byte(tc.size), tc.err
				}
				return nil, nil
			}}
			if err := Split(context.Background(), r, "/w", "proj/s", []string{"claude", "x"}); err != nil {
				t.Fatal(err)
			}
			want(t, r, "rex block call size",
				"rex split --split="+tc.side+" --cwd /w --label proj/s --json -- sh -c "+holdOnFail+" sh claude x")
		})
	}
}

func TestRexSend(t *testing.T) {
	env(t, "block:me", "")
	r := fake("")
	if err := Send(context.Background(), r, "block:9", "hi there"); err != nil {
		t.Fatal(err)
	}
	want(t, r, "rex block send -b block:9 -- hi there", "rex block send-key -b block:9 enter")
}
