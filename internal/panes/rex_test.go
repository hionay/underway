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
