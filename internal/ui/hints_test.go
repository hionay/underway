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
		left   bool
		acts   []config.Action
		agents int
		want   string
	}{
		{"draft", false, false, config.Defaults, 1, "w write · r ready · e edit"},
		{"ready", false, false, config.Defaults, 1, "g run · G bg · w write · e edit"},
		{"active", true, false, config.Defaults, 1, "a focus · s steward · v review · h handover"},
		{"active", false, false, config.Defaults, 1, "g continue · v review · c finish"},
		{plan.Invalid, false, false, config.Defaults, 1, "e edit"},
		{"done", false, false, config.Defaults, 1, "u draft · e edit"},
		{"dropped", false, false, config.Defaults, 1, "u draft · e edit"},
		{"done", false, true, config.Defaults, 1, "c finish · u draft · e edit"},
		{"dropped", false, true, config.Defaults, 1, "c finish · u draft · e edit"},
		{"active", true, false, config.Defaults, 2, "a focus · s steward · v review · h handover · tab agent"},
		{"active", false, false, noV, 1, "g continue · c finish"},
	} {
		if got := hintLine(hints(plan.Plan{Status: tc.status}, tc.pane, tc.left, tc.acts, tc.agents)); got != tc.want {
			t.Errorf("%s pane=%v agents=%d: got %q, want %q", tc.status, tc.pane, tc.agents, got, tc.want)
		}
	}
}

func TestKeyHintsKeepsText(t *testing.T) {
	for _, s := range []string{"enter detail · g continue · c finish", "g run · …"} {
		if got := ansi.Strip(keyHints(s)); got != s {
			t.Errorf("keyHints(%q) = %q", s, got)
		}
	}
}
