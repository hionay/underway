package ui

import (
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/hionay/underway/internal/config"
	"github.com/hionay/underway/internal/plan"
)

func TestHints(t *testing.T) {
	noV := []config.Action{config.Defaults[0], config.Defaults[1], config.Defaults[3]}
	for _, tc := range []struct {
		status string
		pane   bool
		acts   []config.Action
		agents int
		want   string
	}{
		{"draft", false, config.Defaults, 1, "w write · r ready · e edit"},
		{"ready", false, config.Defaults, 1, "g run · G bg · w write · e edit"},
		{"active", true, config.Defaults, 1, "a focus · s steward · v review · h handover"},
		{"active", false, config.Defaults, 1, "g continue · v review · c close"},
		{plan.Invalid, false, config.Defaults, 1, "e edit"},
		{"done", false, config.Defaults, 1, "u draft · e edit"},
		{"dropped", false, config.Defaults, 1, "u draft · e edit"},
		{"active", true, config.Defaults, 2, "a focus · s steward · v review · h handover · tab agent"},
		{"active", false, noV, 1, "g continue · c close"},
	} {
		if got := hintLine(hints(plan.Plan{Status: tc.status}, tc.pane, tc.acts, tc.agents)); got != tc.want {
			t.Errorf("%s pane=%v agents=%d: got %q, want %q", tc.status, tc.pane, tc.agents, got, tc.want)
		}
	}
}

func TestKeyHintsKeepsText(t *testing.T) {
	for _, s := range []string{"enter detail · g continue · c close", "g run · …"} {
		if got := ansi.Strip(keyHints(s)); got != s {
			t.Errorf("keyHints(%q) = %q", s, got)
		}
	}
}
