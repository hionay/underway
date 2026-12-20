package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/hionay/underway/internal/plan"
)

// resolve finds the plan arg names: a path to an existing .md file, else project/slug,
// else a bare slug matched across projects (done and dropped included).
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
			// compared with symlinks resolved (/var vs /private/var, a symlinked plans folder);
			// Load gets the path under root, the way it lists plans
			rel, err := filepath.Rel(realPath(absRoot), realPath(abs))
			if err != nil || rel == ".." || strings.HasPrefix(rel, "../") {
				return plan.Plan{}, fmt.Errorf("%s is outside the plans folder %s", arg, root)
			}
			return plan.Load(root, filepath.Join(absRoot, rel))
		}
		if filepath.IsAbs(arg) || strings.HasPrefix(arg, "./") || strings.HasPrefix(arg, "../") || strings.HasPrefix(arg, "~") {
			return plan.Plan{}, fmt.Errorf("no plan file %s", arg) // a path, not project/slug
		}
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
