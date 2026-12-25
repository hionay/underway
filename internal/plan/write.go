package plan

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"gopkg.in/yaml.v3"
)

// Writers edit single lines in place and leave every other byte of the file alone.
// yaml.v3 Nodes only locate the lines; nothing is re-marshalled.

var SlugRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// logTime is how a Log entry's time is written. Entries from before it have only the date.
const logTime = "2006-01-02 15:04"

// Template is the file `underway new` writes: repo, title, why, time.
// An empty why gives the same bytes as `plan`.
const Template = "---\nstatus: draft\nrepo: %s\nprs: []\nblocked_by: []\n---\n# %s\n\n## Why\n\n%s## Log\n- %s Captured.\n"

// Create writes a new draft at root/project/slug.md and returns its path.
// why, trimmed, goes under ## Why. It refuses to overwrite an existing file.
func Create(root, project, slug, title, why, repo string, now time.Time) (string, error) {
	if !SlugRE.MatchString(slug) {
		return "", fmt.Errorf("slug must match %s", SlugRE)
	}
	if project == "" || project == "." || project == ".." || filepath.Base(project) != project {
		return "", fmt.Errorf("bad project name %q", project)
	}
	f := filepath.Join(root, project, slug+".md")
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		return "", err
	}
	w, err := os.OpenFile(f, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, os.ErrExist) {
		return "", fmt.Errorf("%s exists", f)
	} else if err != nil {
		return "", err
	}
	if title == "" {
		title = slug
	}
	if why = strings.TrimSpace(why); why != "" {
		why += "\n\n"
	}
	_, err = fmt.Fprintf(w, Template, repo, title, why, now.Format(logTime))
	return f, errors.Join(err, w.Close())
}

// SetStatus sets the status value, adding the key if it is missing.
func SetStatus(path, status string) error { return setScalar(path, "status", status) }

// SetRepo sets the repo value, adding the key if it is missing.
func SetRepo(path, repo string) error { return setScalar(path, "repo", repo) }

func setScalar(path, name, value string) error {
	return edit(path, func(lines []string, end int, top *yaml.Node) ([]string, error) {
		k, v := field(top, name)
		if k == nil {
			return slices.Insert(lines, 1, name+": "+value), nil
		}
		if v.Kind != yaml.ScalarNode || v.Line != k.Line {
			return nil, errors.New(name + " is not a one-line value")
		}
		lines[k.Line] = lines[k.Line][:k.Column-1] + name + ": " + value + suffix(v.LineComment)
		return lines, nil
	})
}

// AddPR appends pr to the prs list unless it is already there.
func AddPR(path, pr string) error {
	return edit(path, func(lines []string, end int, top *yaml.Node) ([]string, error) {
		k, v := field(top, "prs")
		if k == nil {
			return slices.Insert(lines, end, "prs: ["+pr+"]"), nil
		}
		if v.Kind == yaml.ScalarNode && v.Tag == "!!null" && v.Line == k.Line {
			lines[k.Line] = lines[k.Line][:k.Column-1] + "prs: [" + pr + "]" + suffix(v.LineComment)
			return lines, nil
		}
		if v.Kind != yaml.SequenceNode {
			return nil, errors.New("prs is not a list")
		}
		for _, n := range v.Content {
			if n.Value == pr {
				return lines, nil
			}
		}
		if v.Style&yaml.FlowStyle == 0 { // block list: copy the last item's "  - " prefix
			last := v.Content[len(v.Content)-1]
			if last.Kind != yaml.ScalarNode {
				return nil, errors.New("prs holds a non-scalar item")
			}
			return slices.Insert(lines, last.Line+1, lines[last.Line][:last.Column-1]+pr), nil
		}
		l := lines[k.Line]
		code := l[:len(l)-len(suffix(v.LineComment))]
		i := strings.LastIndexByte(code, ']')
		if i < 0 || (len(v.Content) > 0 && v.Content[len(v.Content)-1].Line != k.Line) {
			return nil, errors.New("prs is a multi-line flow list")
		}
		sep := ", "
		if len(v.Content) == 0 {
			sep = ""
		}
		lines[k.Line] = l[:i] + sep + pr + l[i:]
		return lines, nil
	})
}

// edit loads the front matter and lets fn change lines, where lines[0] is the
// opening "---", lines[n] is front matter line n (yaml Line numbers), and
// lines[end] is the closing "---". A file without front matter gets one.
func edit(path string, fn func(lines []string, end int, top *yaml.Node) ([]string, error)) error {
	return rewrite(path, func(s string) (string, error) {
		lines := strings.Split(s, "\n")
		if strings.TrimRight(lines[0], "\r") != "---" {
			lines = append([]string{"---", "---"}, lines...)
		}
		end := slices.IndexFunc(lines[1:], func(l string) bool { return strings.TrimRight(l, "\r") == "---" }) + 1
		if end == 0 {
			return "", errors.New("front matter is not closed")
		}
		var doc yaml.Node
		if err := yaml.Unmarshal([]byte(strings.Join(lines[1:end], "\n")), &doc); err != nil {
			return "", fmt.Errorf("front matter: %w", err)
		}
		top := &yaml.Node{Kind: yaml.MappingNode}
		if len(doc.Content) > 0 {
			top = doc.Content[0]
		}
		if top.Kind != yaml.MappingNode || top.Style&yaml.FlowStyle != 0 { // a {...} mapping shares lines between keys
			return "", errors.New("front matter is not a block mapping")
		}
		lines, err := fn(lines, end, top)
		return strings.Join(lines, "\n"), err
	})
}

// AppendLog adds "- YYYY-MM-DD HH:MM text" as the last line of the ## Log section,
// creating the section at the end of the file if there is none.
func AppendLog(path string, now time.Time, text string) error {
	entry := "- " + now.Format(logTime) + " " + strings.Join(strings.Fields(text), " ")
	return rewrite(path, func(s string) (string, error) {
		lines := strings.Split(s, "\n")
		at, f := -1, fence("") // at: insert index, after the Log section's last non-blank line
		for i, l := range lines {
			heading := !f.step(l) && (strings.HasPrefix(l, "# ") || strings.HasPrefix(l, "## "))
			if at >= 0 && heading {
				break
			}
			if heading && strings.HasPrefix(l, "## ") && strings.TrimSpace(l[3:]) == "Log" {
				at = i + 1
			} else if at >= 0 && strings.TrimSpace(l) != "" {
				at = i + 1
			}
		}
		if at >= 0 {
			return strings.Join(slices.Insert(lines, at, entry), "\n"), nil
		}
		if s != "" && !strings.HasSuffix(s, "\n") {
			s += "\n"
		}
		return s + "\n## Log\n" + entry + "\n", nil
	})
}

// lock holds an exclusive flock on dir until the returned func runs, so two writers can't both
// read a plan and have the last rename drop the other's change. It locks the folder because the
// rename swaps the plan's inode. A filesystem without flock is written unlocked.
func lock(dir string) (unlock func()) {
	d, err := os.Open(dir)
	if err != nil {
		return func() {}
	}
	for errors.Is(syscall.Flock(int(d.Fd()), syscall.LOCK_EX), syscall.EINTR) {
	}
	return func() { _ = d.Close() } // releases the lock
}

// rewrite replaces the file atomically, keeping its mode.
// A symlink is followed so the link survives; an all-CRLF file stays CRLF.
func rewrite(path string, fn func(string) (string, error)) error {
	path, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	defer lock(filepath.Dir(path))()
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	in := string(b)
	crlf := strings.Contains(in, "\r\n") && strings.Count(in, "\r\n") == strings.Count(in, "\n")
	if crlf {
		in = strings.ReplaceAll(in, "\r\n", "\n")
	}
	out, err := fn(in)
	if err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	if crlf {
		out = strings.ReplaceAll(out, "\n", "\r\n")
	}
	if out == string(b) {
		return nil
	}
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".underway-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.WriteString(out)
	if err = errors.Join(err, tmp.Chmod(fi.Mode()), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// field returns the key and value nodes for name in a mapping.
func field(m *yaml.Node, name string) (*yaml.Node, *yaml.Node) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == name {
			return m.Content[i], m.Content[i+1]
		}
	}
	return nil, nil
}

func suffix(comment string) string {
	if comment == "" {
		return ""
	}
	return " " + comment
}
