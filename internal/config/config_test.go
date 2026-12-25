package config

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestLoadCreatesAndSaves(t *testing.T) {
	path := filepath.Join(t.TempDir(), "underway", "config.toml")
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Actions) != len(Defaults) || c.Actions[0].Key != "w" {
		t.Errorf("default actions: %+v", c.Actions)
	}
	if got := c.AgentNames(); !slices.Equal(got, []string{"claude"}) {
		t.Errorf("agents %q", got)
	}
	if err := c.SaveProject("underway", "/src/underway"); err != nil {
		t.Fatal(err)
	}
	c, err = Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.Projects["underway"] != "/src/underway" {
		t.Errorf("projects: %v", c.Projects)
	}
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), "# underway config.") {
		t.Error("comments lost on save")
	}
}

func TestActionsOverride(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	os.WriteFile(path, []byte(`
plans_dir = "~/p"
[[actions]]
key = "w"
name = "write"
where = "new-pane"
prompt = "/plan-write {slug} quickly"

[[actions]]
key = "t"
name = "test"
where = "agent-pane"
prompt = "run the tests"
`), 0o644)
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Actions) != len(Defaults)+1 || c.Actions[0].Prompt != "/plan-write {slug} quickly" || c.Actions[len(Defaults)].Key != "t" {
		t.Errorf("actions: %+v", c.Actions)
	}
	t.Setenv("PLANS_DIR", "")
	if home, _ := os.UserHomeDir(); c.Root() != filepath.Join(home, "p") {
		t.Errorf("root %s", c.Root())
	}
	if err := c.SaveProject("x", "/x"); err != nil { // no [projects] table yet
		t.Fatal(err)
	}
	if c, err = Load(path); err != nil || c.Projects["x"] != "/x" {
		t.Errorf("appended [projects]: %v %v", c, err)
	}

	os.WriteFile(path, []byte("[[actions]]\nkey = \"w\"\nmodel = \"opus\"\n"), 0o644)
	if c, err = Load(path); err != nil || !reflect.DeepEqual(c.Actions[0], Action{Key: "w", Name: "write", Where: NewPane, Prompt: "/plan-write {path}", Effort: "medium", Model: "opus"}) {
		t.Errorf("partial override: %+v %v", c.Actions[0], err)
	}
	os.WriteFile(path, []byte("[[actions]]\nkey = \"s\"\nwhere = \"new-pane\"\n"), 0o644)
	if c, err = Load(path); err != nil || c.Actions[1].Where != NewPane || c.Actions[1].Prompt != "/steward" {
		t.Errorf("where override: %+v %v", c.Actions[1], err)
	}
	os.WriteFile(path, []byte("[[actions]]\nkey = \"t\"\nwhere = \"new-pane\"\n"), 0o644)
	if _, err := Load(path); err == nil {
		t.Error("custom action without prompt accepted")
	}

	os.WriteFile(path, []byte("[[actions]]\nkey = \"q\"\nprompt = \"x\"\nwhere = \"elsewhere\"\n"), 0o644)
	if _, err := Load(path); err == nil {
		t.Error("bad where accepted")
	}
	os.WriteFile(path, []byte("[[actions]]\nkey = \"o\"\nprompt = \"x\"\nwhere = \"new-pane\"\n"), 0o644)
	if _, err := Load(path); err == nil {
		t.Error("action on the group-by key accepted")
	}
	os.WriteFile(path, []byte("[[actions]]\nkey = \"z\"\nprompt = \"x\"\nwhere = \"new-pane\"\n"), 0o644)
	if _, err := Load(path); err == nil || !strings.Contains(err.Error(), `key "z" is taken`) {
		t.Errorf("action on the undo key: %v", err)
	}
}

func TestAgents(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	os.WriteFile(path, []byte(`
[agents.agy]
cmd = ["env", "X=1", "agy", "-i"]
[agents.codex]
cmd = ["codex"]
[[actions]]
key = "v"
name = "review"
where = "new-pane"
prompt = "claude review {path}"
[actions.agents]
agy = "agy review {path}"
`), 0o644)
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := c.AgentNames(); !slices.Equal(got, []string{"claude", "agy", "codex"}) {
		t.Errorf("names %q", got)
	}
	if !slices.Equal(c.Agents["claude"].Cmd, []string{"claude"}) || c.Agents["agy"].Name != "agy" {
		t.Errorf("agents %+v", c.Agents)
	}
	var v Action
	for _, a := range c.Actions {
		if a.Key == "v" {
			v = a
		}
	}
	for _, tc := range []struct {
		agent, want string
		ok          bool
	}{{"agy", "agy review {path}", true}, {"claude", "claude review {path}", true}, {"codex", "", false}} {
		if got, ok := v.PromptFor(tc.agent); got != tc.want || ok != tc.ok {
			t.Errorf("PromptFor(%s) = %q %v", tc.agent, got, ok)
		}
	}
	if got, ok := Defaults[0].PromptFor("agy"); got != "" || ok {
		t.Errorf("default PromptFor(agy) = %q %v", got, ok)
	}
}

func TestAgentsInvalid(t *testing.T) {
	act := "[[actions]]\nkey = \"v\"\nname = \"review\"\nwhere = \"new-pane\"\nprompt = \"x\"\n[actions.agents]\n"
	for _, tc := range []struct {
		toml string
		want []string
	}{
		{"[agents.agy]\ncmd = []\n", []string{"agy", "cmd"}},
		{act + "agyy = \"x\"\n", []string{`"review"`, "agyy"}},
		{act + "claude = \"x\"\n", []string{"prompt"}},
		{"[agents.agy]\ncmd = [\"agy\"]\n" + act + "agy = \"\"\n", []string{"agy", "empty"}},
	} {
		path := filepath.Join(t.TempDir(), "config.toml")
		os.WriteFile(path, []byte(tc.toml), 0o644)
		_, err := Load(path)
		for _, w := range tc.want {
			if err == nil || !strings.Contains(err.Error(), w) {
				t.Errorf("%q: got %v, want %q", tc.toml, err, w)
			}
		}
	}
}

func TestAutoRun(t *testing.T) {
	for _, tc := range []struct {
		toml string
		want int
	}{
		{"auto_run = 2\n", 2},
		{"plans_dir = \"~/p\"\n", 0},
	} {
		path := filepath.Join(t.TempDir(), "config.toml")
		os.WriteFile(path, []byte(tc.toml), 0o644)
		c, err := Load(path)
		if err != nil || c.AutoRun != tc.want {
			t.Errorf("%q: err %v, want auto_run %d", tc.toml, err, tc.want)
		}
	}
	path := filepath.Join(t.TempDir(), "config.toml")
	os.WriteFile(path, []byte("auto_run = -1\n"), 0o644)
	if _, err := Load(path); err == nil || !strings.Contains(err.Error(), "auto_run") {
		t.Errorf("auto_run = -1: %v", err)
	}
}

func TestHandoverTokens(t *testing.T) {
	for _, tc := range []struct {
		toml string
		want int
	}{
		{"", 150000},
		{"handover_tokens = 100000\n", 100000},
		{"handover_tokens = 0\n", 0},
	} {
		path := filepath.Join(t.TempDir(), "c.toml")
		os.WriteFile(path, []byte(tc.toml), 0o644)
		c, err := Load(path)
		if err != nil || c.HandoverTokens != tc.want {
			t.Errorf("%q: err %v, want %d", tc.toml, err, tc.want)
		}
	}
	path := filepath.Join(t.TempDir(), "c.toml")
	os.WriteFile(path, []byte("handover_tokens = -1\n"), 0o644)
	if _, err := Load(path); err == nil || !strings.Contains(err.Error(), "handover_tokens") {
		t.Errorf("-1: %v", err)
	}
	// a fresh file gets the default and a commented template line
	fresh := filepath.Join(t.TempDir(), "n.toml")
	if c, err := Load(fresh); err != nil || c.HandoverTokens != 150000 {
		t.Errorf("fresh: %v %v", c, err)
	}
	if b, _ := os.ReadFile(fresh); !strings.Contains(string(b), "# handover_tokens = 150000") {
		t.Errorf("template lacks handover_tokens:\n%s", b)
	}
}

func TestSaveProjectKeepsFile(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"moved checkout", "[projects]\na = \"/a\"\n\"x\" = \"/old\" # mine\nb = \"/b\"\n", "[projects]\na = \"/a\"\n\"x\" = \"/new\" # mine\nb = \"/b\"\n"},
		{"bare key, # in the path", "[projects]\n  x='/o#ld'\n", "[projects]\n\"x\" = \"/new\"\n"},
		{"comment after the header", "[projects] # checkouts\na = \"/a\"\n", "[projects] # checkouts\n\"x\" = \"/new\"\na = \"/a\"\n"},
		{"same key in another table", "[projects]\na = \"/a\"\n[agents.y]\ncmd = [\"y\"]\nx = \"/old\"\n", "[projects]\n\"x\" = \"/new\"\na = \"/a\"\n[agents.y]\ncmd = [\"y\"]\nx = \"/old\"\n"},
		{"CRLF, replaced", "[projects]\r\nx = \"/old\"\r\n", "[projects]\r\n\"x\" = \"/new\"\r\n"},
		{"CRLF, comment", "[projects]\r\nx = \"/old\" # c\r\n", "[projects]\r\n\"x\" = \"/new\" # c\r\n"},
		{"CRLF, inserted", "[projects]\r\n", "[projects]\r\n\"x\" = \"/new\"\r\n"},
		{"commented-out line", "[projects]\n# x = \"/old\"\n", "[projects]\n\"x\" = \"/new\"\n# x = \"/old\"\n"},
	} {
		path := filepath.Join(t.TempDir(), "config.toml")
		os.WriteFile(path, []byte(c.in), 0o644)
		cfg, err := Load(path)
		if err != nil {
			t.Fatal(c.name, err)
		}
		if err := cfg.SaveProject("x", "/new"); err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
		if b, _ := os.ReadFile(path); string(b) != c.want {
			t.Errorf("%s: got\n%s\nwant\n%s", c.name, b, c.want)
		}
		if cfg.Projects["x"] != "/new" {
			t.Errorf("%s: projects %v", c.name, cfg.Projects)
		}
	}
}

// A config linked from a dotfiles repo stays a link, and the file it points to gets the change.
func TestSaveProjectSymlink(t *testing.T) {
	real, link := filepath.Join(t.TempDir(), "real.toml"), filepath.Join(t.TempDir(), "config.toml")
	os.WriteFile(real, []byte("[projects]\n"), 0o600)
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	c, err := Load(link)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SaveProject("x", "/x"); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link was replaced: %v %v", fi, err)
	}
	if b, _ := os.ReadFile(real); !strings.Contains(string(b), `"x" = "/x"`) {
		t.Errorf("target: %s", b)
	}
	if fi, err := os.Stat(real); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("target's mode changed: %v %v", fi.Mode(), err)
	}
}
