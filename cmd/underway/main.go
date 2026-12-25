// Command underway is a TUI for the plans-and-agents workflow.
package main

import (
	"context"
	"fmt"
	"os"
	"runtime/debug"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hionay/underway/internal/config"
	"github.com/hionay/underway/internal/plan"
	"github.com/hionay/underway/internal/run"
	"github.com/hionay/underway/internal/ui"
	"github.com/hionay/underway/skills"
)

// version is set by release builds: -ldflags "-X main.version=v1.2.3".
var version string

// buildVersion is version, else what go install recorded, else "(devel)".
func buildVersion() string {
	if version != "" {
		return version
	}
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" {
		return bi.Main.Version
	}
	return "(devel)"
}

const usage = `usage:
  underway                      start the TUI
  underway ls [project] [-a] [--json]
                                list plans with their PR states and what needs you; -a adds done
                                and dropped, --json prints one array for scripts
  underway log <plan> <text...> add a line with the date and time to the plan's Log
  underway status <plan> draft|active
                                set the status; ready, done and dropped are yours, in the TUI
  underway new <slug> [title]   create a draft plan and print its path
  underway install-skills [-f]  install the Claude skills underway's actions call
  underway doctor               check git, gh, claude, Rex or tmux, the skills and the config
  underway version              print the version
`

func main() {
	if err := mainErr(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "underway:", err)
		os.Exit(1)
	}
}

func mainErr(args []string) error {
	r := run.Exec{}
	if len(args) == 0 {
		cfg, err := config.Load(config.Path())
		if err != nil {
			return err
		}
		m := ui.New(cfg, r)
		m.Version = buildVersion()
		if dir, derr := skills.Dir(); derr == nil {
			m.StaleSkills = skills.AnyMissing(skills.FS, dir)
		}
		_, err = tea.NewProgram(m).Run()
		fmt.Print(ansi.ResetModeLightDark) // else the shell gets theme reports as typed text
		return err
	}
	root := plan.Dir() // agents and hooks call ls and new: a broken config must not break them, only lose plans_dir
	if cfg, err := config.Load(config.Path()); err == nil {
		root = cfg.Root()
	}
	switch args[0] {
	case "ls":
		return ls(context.Background(), os.Stdout, r, root, args[1:])
	case "log":
		return logCmd(root, args[1:], time.Now())
	case "status":
		return statusCmd(root, args[1:])
	case "new":
		return newPlan(context.Background(), os.Stdout, r, root, args[1:])
	case "install-skills":
		dest, err := skills.Dir()
		if err != nil {
			return err
		}
		return installSkills(os.Stdout, skills.FS, dest, args[1:])
	case "doctor":
		dest, err := skills.Dir()
		if err != nil {
			return err
		}
		return doctor(context.Background(), os.Stdout, r, skills.FS, dest, config.Path())
	case "version", "-v", "--version":
		fmt.Println("underway", buildVersion())
		return nil
	case "-h", "--help", "help":
		fmt.Print(usage)
		return nil
	}
	fmt.Fprint(os.Stderr, usage)
	return fmt.Errorf("unknown command %q", args[0])
}
