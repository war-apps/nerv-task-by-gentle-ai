package config

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/war-apps/nerv-kit-by-gentle-ai/layered"
	"github.com/war-apps/nerv-kit-by-gentle-ai/runner"

	"github.com/war-apps/nerv-task-by-gentle-ai/internal/provider"
)

// personalTopLevel are the machine-scoped keys every user sets for
// themselves; they are never read from the repository file.
var personalTopLevel = map[string]bool{
	"timer_store":       true,
	"stale_after_hours": true,
	"rounding_minutes":  true,
}

// Rules classify task.yaml's keys for the layered resolver: the static
// personal keys plus providers.<name>.<key> for every scope: user key the
// given manifests declare. nerv-task has no repository-only key.
func Rules(manifests []*provider.Manifest) layered.Rules {
	personal := map[string]bool{}
	for key := range personalTopLevel {
		personal[key] = true
	}
	for _, m := range manifests {
		for _, k := range m.Config {
			if k.Scope == "user" {
				personal[strings.ToLower("providers."+m.Name+"."+k.Key)] = true
			}
		}
	}
	return layered.Rules{Personal: func(path string) bool { return personal[path] }}
}

// Initialized reports whether the repository at root was initialized for
// nerv-task: its .ai-workflow/task.yaml exists.
func Initialized(root string) bool {
	if root == "" {
		return false
	}
	_, err := os.Stat(RepoPath(root))
	return err == nil
}

// LayeredPaths finds task.yaml's three files for cwd. Outside a repository
// initialized for nerv-task only the global file is read: a stray local
// file never applies.
func LayeredPaths(ctx context.Context, r runner.Runner, home, goos, cwd string) (layered.Paths, error) {
	p, err := layered.Discover(ctx, r, home, goos, Tool, cwd)
	if err != nil {
		return layered.Paths{}, err
	}
	p.Global = UserPath(home, goos)
	if !Initialized(p.Root) {
		p.Repo, p.Local = "", ""
	}
	return p, nil
}

// ParseScope reads a --scope value.
func ParseScope(s string) (layered.Layer, error) {
	switch layered.Layer(s) {
	case layered.Global, layered.Repo, layered.Local:
		return layered.Layer(s), nil
	}
	return "", fmt.Errorf("unknown scope %q: use global, repo or local", s)
}

// Load resolves task.yaml's layers. The global file's defaults: block is
// the seed nerv-task init copies into a new repository file, not
// configuration, so it is left out of the result.
func Load(p layered.Paths, manifests []*provider.Manifest) (layered.Resolved, error) {
	res, err := layered.Load(p, Rules(manifests))
	if err != nil {
		return layered.Resolved{}, err
	}
	delete(res.Values, "defaults")
	for key := range res.Sources {
		if key == "defaults" || strings.HasPrefix(key, "defaults.") {
			delete(res.Sources, key)
		}
	}
	for i, w := range res.Warnings {
		res.Warnings[i] = strings.Replace(w, "(nerv migrate offers this)", "(nerv-task migrate offers this)", 1)
	}
	return res, nil
}
