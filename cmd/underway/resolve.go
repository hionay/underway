package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/hionay/underway/internal/plan"
)

// resolve finds the plan arg names: a path to an existing .md file, else project/slug,
// else a bare slug matched across projects (done and dropped included). Both names may end in .md.
func resolve(root, arg string) (plan.Plan, error) {
	if strings.HasSuffix(arg, ".md") {
		fi, err := os.Stat(arg)
		if err == nil && !fi.IsDir() {
			abs, err := filepath.Abs(arg)
			if err != nil {
				return plan.Plan{}, err
			}
			absRoot, err := filepath.Abs(root)
			if err != nil {
				return plan.Plan{}, err
			}
			if rel, err := filepath.Rel(absRoot, abs); err == nil && rel != ".." && !strings.HasPrefix(rel, "../") {
				return plan.Load(root, abs) // before resolving symlinks: the plan or its folder may link elsewhere
			}
			// compared with symlinks resolved (/var vs /private/var, a symlinked plans folder);
			// Load gets the path under root, the way it lists plans
			if rel, err := filepath.Rel(realPath(absRoot), realPath(abs)); err == nil && rel != ".." && !strings.HasPrefix(rel, "../") {
				return plan.Load(root, filepath.Join(absRoot, rel))
			}
			// the same file under another path: a plan that is a symlink, given by where it points
			files, _ := filepath.Glob(filepath.Join(absRoot, "*", "*.md"))
			for _, f := range files {
				if pfi, err := os.Stat(f); err == nil && os.SameFile(fi, pfi) {
					return plan.Load(root, f)
				}
			}
			return plan.Plan{}, fmt.Errorf("%s is outside the plans folder %s", arg, root)
		}
		if filepath.IsAbs(arg) || strings.HasPrefix(arg, "./") || strings.HasPrefix(arg, "../") || strings.HasPrefix(arg, "~") {
			return plan.Plan{}, fmt.Errorf("no plan file %s", arg) // a path, not project/slug
		}
		arg = strings.TrimSuffix(arg, ".md")
	}
	if project, slug, ok := strings.Cut(arg, "/"); ok && project != "" && slug != "" && !strings.ContainsAny(slug, "/*?[") && !strings.ContainsAny(project, "*?[\\") {
		f := filepath.Join(root, project, slug+".md")
		if fi, err := os.Stat(f); err == nil && !fi.IsDir() {
			return plan.Load(root, f)
		}
		return plan.Plan{}, fmt.Errorf("no plan %s", arg)
	}
	if strings.ContainsAny(arg, "/*?[\\") || arg == "" {
		return plan.Plan{}, fmt.Errorf("no plan %s", arg)
	}
	files, err := filepath.Glob(filepath.Join(root, "*", arg+".md"))
	if err != nil {
		return plan.Plan{}, err
	}
	switch len(files) {
	case 0:
		return plan.Plan{}, fmt.Errorf("no plan %s", arg)
	case 1:
		return plan.Load(root, files[0])
	}
	var names []string
	for _, f := range files {
		rel, _ := filepath.Rel(root, f)
		names = append(names, rel)
	}
	return plan.Plan{}, fmt.Errorf("%s is ambiguous: %s", arg, strings.Join(names, ", "))
}

// realPath resolves symlinks in p, or returns p when it can't.
func realPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}
