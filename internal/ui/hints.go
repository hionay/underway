package ui

import (
	"strings"

	"charm.land/bubbles/v2/key"

	"github.com/hionay/underway/internal/config"
	"github.com/hionay/underway/internal/plan"
	"github.com/hionay/underway/internal/tag"
)

// hints are the keys that fit p's status, for the short help and the detail view.
// left reports that a done or dropped plan still has something to clean up.
// Action keys (w s v) are looked up in acts and skipped when not configured.
func hints(p plan.Plan, hasPane, left bool, acts []config.Action, agents int) []key.Binding {
	var ks []key.Binding
	add := func(k, desc string) { ks = append(ks, key.NewBinding(key.WithKeys(k), key.WithHelp(k, desc))) }
	act := func(k string) {
		for _, a := range acts {
			if a.Key == k {
				add(k, a.Name)
				return
			}
		}
	}
	if _, ok := tag.Question(p); ok {
		add("i", "answer")
	}
	switch {
	case p.Status == "draft":
		act("w")
		add("r", "ready")
		add("e", "edit")
	case p.Status == "ready":
		add("g", "run")
		add("G", "bg")
		act("w")
		add("e", "edit")
	case p.Status == "active" && hasPane:
		add("a", "focus")
		act("s")
		act("v")
		add("h", "handover")
	case p.Status == "active":
		add("g", "continue")
		act("v")
		add("c", "finish")
	case p.Status == plan.Invalid:
		add("e", "edit")
	case p.Hidden():
		if left {
			add("c", "finish")
		}
		add("u", "draft")
		add("e", "edit")
	}
	if agents > 1 {
		add("tab", "agent")
	}
	return ks
}

// hintLine renders ks as "g run · G bg".
func hintLine(ks []key.Binding) string {
	s := make([]string, len(ks))
	for i, k := range ks {
		s[i] = k.Help().Key + " " + k.Help().Desc
	}
	return strings.Join(s, " · ")
}
