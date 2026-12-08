// Command plandeck is a TUI for the plans-and-agents workflow.
package main

import (
	"context"
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"

	"github.com/hionay/plandeck/internal/plan"
	"github.com/hionay/plandeck/internal/run"
	"github.com/hionay/plandeck/internal/ui"
)

const usage = `usage:
  plandeck                    start the TUI
  plandeck ls [project] [-a]  list plans (same output as plans)
  plandeck new <slug> [title] create a draft plan, print its path (same as plan)
`

func main() {
	if err := mainErr(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "plandeck:", err)
		os.Exit(1)
	}
}

func mainErr(args []string) error {
	root, r := plan.Dir(), run.Exec{}
	if len(args) == 0 {
		_, err := tea.NewProgram(ui.New(root, r)).Run()
		return err
	}
	switch args[0] {
	case "ls":
		return ls(context.Background(), os.Stdout, r, root, args[1:])
	case "new":
		return newPlan(context.Background(), os.Stdout, r, root, args[1:])
	case "-h", "--help", "help":
		fmt.Print(usage)
		return nil
	}
	fmt.Fprint(os.Stderr, usage)
	return fmt.Errorf("unknown command %q", args[0])
}
