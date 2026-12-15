package config

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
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
	if err := checkLocalUntracked(ctx, r, p.Local); err != nil {
		return layered.Paths{}, err
	}
	return p, nil
}

// checkLocalUntracked refuses a local file that git tracks: it was written
// by whoever committed it, not by this user, so reading it as the user's
// own layer would let a repository set anyone's personal keys. It fails
// closed: a symlinked file or directory, or a git that cannot answer, is
// refused too. Tracked names are compared case-insensitively, because on a
// case-insensitive file system a committed .AI-WORKFLOW/TASK.LOCAL.YAML is
// the file opened as .ai-workflow/task.local.yaml; a .ai-workflow recorded
// as a gitlink (a submodule) counts as tracked as well.
func checkLocalUntracked(ctx context.Context, r runner.Runner, local string) error {
	if local == "" {
		return nil
	}
	if _, err := os.Lstat(local); err != nil {
		return nil
	}
	dir := filepath.Dir(local)
	for _, path := range []string{dir, local} {
		if err := CheckFileNotSymlink(path); err != nil {
			return err
		}
	}
	root := filepath.Dir(dir)
	want := filepath.Base(dir) + "/" + filepath.Base(local)
	// :(icase) matches the directory in any case; a gitlink (submodule) at
	// the directory itself is listed as the directory's own path.
	stdout, stderr, code, err := r.Run(ctx, "git", "-C", root, "ls-files", "-z", "--", ":(icase)"+filepath.Base(dir))
	if err != nil || code != 0 {
		return fmt.Errorf("cannot tell whether %s is tracked by git (%s): refusing to read it", local, strings.TrimSpace(stderr))
	}
	for _, tracked := range strings.Split(stdout, "\x00") {
		if strings.EqualFold(tracked, want) || strings.EqualFold(tracked, filepath.Base(dir)) {
			return fmt.Errorf("%s is tracked by git: a local file belongs to one user and must not be committed (run git rm --cached %s)", local, tracked)
		}
	}
	return nil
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
