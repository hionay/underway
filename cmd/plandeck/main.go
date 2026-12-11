// Command plandeck is a TUI for the plans-and-agents workflow.
package main

import (
	"context"
	"fmt"
	"os"
	"runtime/debug"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hionay/plandeck/internal/config"
	"github.com/hionay/plandeck/internal/plan"
	"github.com/hionay/plandeck/internal/run"
	"github.com/hionay/plandeck/internal/ui"
	"github.com/hionay/plandeck/skills"
)

const usage = `usage:
  plandeck                      start the TUI
  plandeck ls [project] [-a]    list plans with their PR states; -a adds done and dropped
  plandeck new <slug> [title]   create a draft plan and print its path
  plandeck install-skills [-f]  install the Claude skills plandeck's actions call
  plandeck doctor               check git, gh, claude, Rex or tmux, the skills and the config
  plandeck version              print the version
`

func main() {
	if err := mainErr(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "plandeck:", err)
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
		v := "(devel)"
		if bi, ok := debug.ReadBuildInfo(); ok {
			v = bi.Main.Version
		}
		fmt.Println("plandeck", v)
		return nil
	case "-h", "--help", "help":
		fmt.Print(usage)
		return nil
	}
	fmt.Fprint(os.Stderr, usage)
	return fmt.Errorf("unknown command %q", args[0])
}
