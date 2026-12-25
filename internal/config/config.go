// Package config reads ~/.config/underway/config.toml: plans dir, project checkouts and prompt actions.
package config

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/hionay/underway/internal/plan"
)

// Action is a prompt action: a key that starts Claude with a prompt.
type Action struct {
	Key    string            `toml:"key"`
	Name   string            `toml:"name"`
	Where  string            `toml:"where"` // NewPane or AgentPane
	Prompt string            `toml:"prompt"`
	Effort string            `toml:"effort"`
	Model  string            `toml:"model"`
	Agents map[string]string `toml:"agents"` // agent name -> prompt, for agents other than claude
}

// PromptFor is the action's prompt under agent; false when it has none for that agent.
func (a Action) PromptFor(agent string) (string, bool) {
	if agent == Claude {
		return a.Prompt, true
	}
	s := a.Agents[agent]
	return s, s != ""
}

// Claude is the built-in agent.
const Claude = "claude"

// Agent is a command new-pane actions start; the prompt is appended as the last argument.
type Agent struct {
	Name string   `toml:"-"`
	Cmd  []string `toml:"cmd"`
}

const (
	NewPane   = "new-pane"
	AgentPane = "agent-pane"
)

// Defaults are the built-in actions; a config entry with the same key overrides the fields it sets.
var Defaults = []Action{
	{Key: "w", Name: "write", Where: NewPane, Prompt: "/plan-write {path}", Effort: "medium"},
	{Key: "s", Name: "steward", Where: AgentPane, Prompt: "/steward"}, // must run in the session that opened the PR
	{Key: "v", Name: "review", Where: NewPane, Prompt: "Review this branch against main for {path} and report the findings. Do not fix anything."},
	{Key: "m", Name: "retro", Where: NewPane, Prompt: "/plan-retro {plans}"},
}

// reserved are list and app keys an action may not take.
const reserved = "jklfoq/?nerdxuzgGaRAchpib"

type Config struct {
	PlansDir string            `toml:"plans_dir"`
	Projects map[string]string `toml:"projects"` // project name -> main checkout
	Actions  []Action          `toml:"actions"`
	Agents   map[string]Agent  `toml:"agents"`
	AutoRun  int               `toml:"auto_run"` // most plan panes auto-run fills; 0 is off
	// HandoverTokens is the context size at which an active plan's agent should hand over; 0 is off.
	HandoverTokens int `toml:"handover_tokens"`
	path           string
}

// DefaultHandoverTokens is the context size where the row turns yellow and the plan is tagged "hand over".
const DefaultHandoverTokens = 150000

const initial = `# underway config. PLANS_DIR, when set, wins over plans_dir.
# plans_dir = "~/plans"

# Start ready plans whose blockers are done and that have no worktree yet, in panes,
# while underway is open in Rex or tmux, up to this many plan panes. 0 is off.
# auto_run = 2

# Context size of an active plan's Claude at which its row turns yellow and the plan is
# tagged "hand over". 0 is off.
# handover_tokens = 150000

# Project name = main checkout. The app fills this in the first time you launch for a project.
[projects]

# Prompt actions. An entry with a built-in key (w s v m) overrides the fields it sets,
# so key = "w" with model = "opus" is enough.
# where = "new-pane" starts claude in the plan's worktree, else its checkout;
# where = "agent-pane" sends the prompt into the plan's running pane.
# {slug}, {path} and {plans} (the plans folder) in prompt are replaced.
# [[actions]]
# key = "w"
# name = "write"
# where = "new-pane"
# prompt = "/plan-write {path}"
# effort = "medium"

# Agents for new-pane actions and g; tab switches between them. claude is built in.
# cmd is the start of the command line; the prompt goes last.
# [agents.agy]
# cmd = ["env", "GOOGLE_CLOUD_PROJECT=my-project", "agy", "-i"]
# An action runs under another agent only with a prompt for it:
# [actions.agents]
# agy = "Review this branch against main for {path}. Change nothing."
`

// Path is $XDG_CONFIG_HOME/underway/config.toml, else ~/.config/underway/config.toml.
func Path() string {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "underway", "config.toml")
}

// Load reads path, writing the initial file first if it does not exist.
func Load(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		b = []byte(initial)
		if err = os.MkdirAll(filepath.Dir(path), 0o755); err == nil {
			err = os.WriteFile(path, b, 0o644)
		}
	}
	if err != nil {
		return nil, err
	}
	c := &Config{path: path, HandoverTokens: DefaultHandoverTokens}
	if _, err := toml.Decode(string(b), c); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if c.AutoRun < 0 {
		return nil, fmt.Errorf("%s: auto_run must be 0 (off) or more", path)
	}
	if c.HandoverTokens < 0 {
		return nil, fmt.Errorf("%s: handover_tokens must be 0 (off) or more", path)
	}
	if c.Projects == nil {
		c.Projects = map[string]string{}
	}
	for k, v := range c.Projects {
		c.Projects[k] = expand(v)
	}
	if c.Agents == nil {
		c.Agents = map[string]Agent{}
	}
	for name, ag := range c.Agents {
		if len(ag.Cmd) == 0 {
			return nil, fmt.Errorf("%s: agents.%s needs a cmd", path, name)
		}
		ag.Name = name
		c.Agents[name] = ag
	}
	if _, ok := c.Agents[Claude]; !ok {
		c.Agents[Claude] = Agent{Name: Claude, Cmd: []string{Claude}}
	}
	acts := append([]Action(nil), Defaults...)
next:
	for _, a := range c.Actions {
		if a.Key != "" && strings.Contains(reserved, a.Key) {
			return nil, fmt.Errorf("%s: action %q: key %q is taken by underway", path, a.Name, a.Key)
		}
		// shortcut: an empty field keeps the built-in's value, so a field cannot be cleared; add an explicit "none" if that is ever needed.
		for _, d := range Defaults {
			if d.Key == a.Key {
				a.Name, a.Where, a.Prompt = cmp.Or(a.Name, d.Name), cmp.Or(a.Where, d.Where), cmp.Or(a.Prompt, d.Prompt)
				a.Effort, a.Model = cmp.Or(a.Effort, d.Effort), cmp.Or(a.Model, d.Model)
				if a.Agents == nil {
					a.Agents = d.Agents
				}
			}
		}
		if len([]rune(a.Key)) != 1 || a.Prompt == "" || (a.Where != NewPane && a.Where != AgentPane) {
			return nil, fmt.Errorf("%s: action %q needs a one-character key, a prompt, and where = %q or %q", path, a.Name, NewPane, AgentPane)
		}
		for name, prompt := range a.Agents {
			if prompt == "" {
				return nil, fmt.Errorf("%s: action %q: agents.%s is empty", path, a.Name, name)
			}
			if name == Claude {
				return nil, fmt.Errorf("%s: action %q: claude's prompt is prompt, not agents.claude", path, a.Name)
			}
			if _, ok := c.Agents[name]; !ok {
				return nil, fmt.Errorf("%s: action %q: no agent %q, add [agents.%s]", path, a.Name, name, name)
			}
		}
		for i := range acts {
			if acts[i].Key == a.Key {
				acts[i] = a
				continue next
			}
		}
		acts = append(acts, a)
	}
	c.Actions = acts
	return c, nil
}

// AgentNames is claude first, then the configured agents sorted by name.
func (c *Config) AgentNames() []string {
	names := []string{Claude}
	for n := range c.Agents {
		if n != Claude {
			names = append(names, n)
		}
	}
	slices.Sort(names[1:])
	return names
}

// Root is the plans dir: PLANS_DIR, else plans_dir, else ~/plans.
func (c *Config) Root() string {
	if os.Getenv("PLANS_DIR") == "" && c.PlansDir != "" {
		return expand(c.PlansDir)
	}
	return plan.Dir()
}

var projectsHeader = regexp.MustCompile(`^\s*\[\s*projects\s*\]\s*(#.*)?$`)

// projectLine reports whether l is name's line in [projects], and the comment that ends it.
func projectLine(l, name string) (comment string, ok bool) {
	has := func(s string) bool {
		var m map[string]any
		_, err := toml.Decode(s, &m)
		return err == nil && m[name] != nil
	}
	if !has(l) {
		return "", false
	}
	for i, r := range l { // the first # whose left side is whole on its own; one inside the path is not
		if r == '#' && has(l[:i]) {
			return " " + l[i:], true
		}
	}
	return "", true
}

// SaveProject records a project's checkout. It replaces the project's line under [projects], or
// inserts one, instead of re-encoding, so the file's comments and order survive.
func (c *Config) SaveProject(name, dir string) error {
	b, err := os.ReadFile(c.path)
	if err != nil {
		return err
	}
	line := strconv.Quote(name) + " = " + strconv.Quote(dir)
	lines := strings.Split(string(b), "\n")
	if at := slices.IndexFunc(lines, projectsHeader.MatchString) + 1; at == 0 {
		lines = []string{strings.TrimRight(string(b), "\n"), "", "[projects]", line, ""}
	} else {
		old, header := 0, lines[at-1]
		for i, l := range lines[at:] {
			if strings.HasPrefix(strings.TrimSpace(l), "[") { // the next table
				break
			}
			if comment, ok := projectLine(strings.TrimSuffix(l, "\r"), name); ok {
				line += comment
				old = 1
				at += i
				break
			}
		}
		if strings.HasSuffix(header, "\r") { // a CRLF file
			line += "\r"
		}
		lines = slices.Replace(lines, at, at+old, line)
	}
	s := strings.Join(lines, "\n")
	var check Config
	if _, err := toml.Decode(s, &check); err != nil || check.Projects[name] != dir {
		return fmt.Errorf("%s: could not add project %s, edit it by hand", c.path, name)
	}
	path, err := filepath.EvalSymlinks(c.path) // a config linked from a dotfiles repo stays a link
	if err != nil {
		return err
	}
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	tmp := path + ".tmp" // rename, so a crash mid-write cannot truncate the config
	if err := errors.Join(os.WriteFile(tmp, []byte(s), fi.Mode().Perm()), os.Chmod(tmp, fi.Mode().Perm())); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	c.Projects[name] = dir
	return nil
}

func expand(p string) string {
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, rest)
	}
	return p
}
