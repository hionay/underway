package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadCreatesAndSaves(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plandeck", "config.toml")
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Actions) != len(Defaults) || c.Actions[0].Key != "w" {
		t.Errorf("default actions: %+v", c.Actions)
	}
	if err := c.SaveProject("plandeck", "/src/plan deck"); err != nil {
		t.Fatal(err)
	}
	c, err = Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.Projects["plandeck"] != "/src/plan deck" {
		t.Errorf("projects: %v", c.Projects)
	}
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), "# plandeck config.") {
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

	os.WriteFile(path, []byte("[[actions]]\nkey = \"q\"\nprompt = \"x\"\nwhere = \"elsewhere\"\n"), 0o644)
	if _, err := Load(path); err == nil {
		t.Error("bad where accepted")
	}
}
