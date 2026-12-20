package main

import (
	"errors"
	"fmt"

	"github.com/hionay/underway/internal/plan"
)

// statusCmd runs `underway status <plan> <status>`. Only draft and active can be set here:
// ready, done and dropped are the user's, so an agent with a shell can't move a plan there.
func statusCmd(root string, args []string) error {
	if len(args) != 2 {
		return errors.New("usage: underway status <plan> draft|active")
	}
	switch s := args[1]; s {
	case "draft", "active":
	case "ready", "done", "dropped":
		return fmt.Errorf("%s is set by you in the TUI (r, d, x)", s)
	default:
		return errors.New("status must be draft or active")
	}
	p, err := resolve(root, args[0])
	if err != nil {
		return err
	}
	if p.Status == "done" || p.Status == "dropped" { // reopening is the user's call too
		return fmt.Errorf("%s is %s; you reopen it in the TUI", p.Label(), p.Status)
	}
	return plan.SetStatus(p.Path, args[1])
}
