package main

import (
	"errors"
	"strings"
	"time"

	"github.com/hionay/underway/internal/plan"
)

// logCmd runs `underway log <plan> <text...>`: it appends a dated line to the plan's ## Log.
func logCmd(root string, args []string, now time.Time) error {
	if len(args) < 2 || strings.TrimSpace(strings.Join(args[1:], " ")) == "" {
		return errors.New("usage: underway log <plan> <text...>")
	}
	p, err := resolve(root, args[0])
	if err != nil {
		return err
	}
	return plan.AppendLog(p.Path, now, strings.Join(args[1:], " "))
}
