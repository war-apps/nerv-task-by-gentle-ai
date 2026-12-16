package config_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/war-apps/nerv-kit-by-gentle-ai/layered"

	"github.com/war-apps/nerv-task-by-gentle-ai/internal/config"
	"github.com/war-apps/nerv-task-by-gentle-ai/internal/provider"
)

func teamwork() []*provider.Manifest {
	return []*provider.Manifest{{
		Name: "teamwork",
		Config: []provider.ConfigKey{
			{Key: "assignee", Scope: "user", Type: "string"},
			{Key: "project_id", Scope: "repo", Type: "string"},
		},
	}}
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRules_PersonalStaticAndProviderUserKeys(t *testing.T) {
	rules := config.Rules(teamwork())
	for _, key := range []string{"timer_store", "stale_after_hours", "rounding_minutes", "providers.teamwork.assignee", "Providers.Teamwork.Assignee"} {
		if !rules.Personal(strings.ToLower(key)) {
			t.Errorf("%s should be personal", key)
		}
	}
	for _, key := range []string{"provider", "ask_when_missing", "providers.teamwork.project_id", "providers.other.assignee"} {
		if rules.Personal(key) {
			t.Errorf("%s should not be personal", key)
		}
	}
	if rules.RepoOnly != nil {
		t.Error("nerv-task has no repository-only keys")
	}
}

func TestLoad_LocalOverRepoOverGlobal(t *testing.T) {
	dir := t.TempDir()
	p := layered.Paths{Tool: "task", Root: dir,
		Global: filepath.Join(dir, "global.yaml"),
		Repo:   filepath.Join(dir, ".ai-workflow", "task.yaml"),
		Local:  filepath.Join(dir, ".ai-workflow", "task.local.yaml")}
	writeFile(t, p.Global, "provider: global\ntimer_store: g\nsubtasks_per_wave: true\n")
	writeFile(t, p.Repo, "provider: repo\nask_when_missing: false\n")
	writeFile(t, p.Local, "timer_store: l\n")

	res, err := config.Load(p, teamwork())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]layered.Layer{"provider": layered.Repo, "timer_store": layered.Local, "subtasks_per_wave": layered.Global, "ask_when_missing": layered.Repo}
	for key, layer := range want {
		if res.Sources[key] != layer {
			t.Errorf("source of %s = %q, want %q", key, res.Sources[key], layer)
		}
	}
	if res.Values["provider"] != "repo" || res.Values["timer_store"] != "l" {
		t.Errorf("values = %v", res.Values)
	}
}

func TestLoad_RepoPersonalIgnoredWithWarning(t *testing.T) {
	dir := t.TempDir()
	p := layered.Paths{Tool: "task", Root: dir,
		Global: filepath.Join(dir, "global.yaml"),
		Repo:   filepath.Join(dir, ".ai-workflow", "task.yaml"),
		Local:  filepath.Join(dir, ".ai-workflow", "task.local.yaml")}
	writeFile(t, p.Global, "providers:\n  teamwork:\n    assignee: me\n")
	writeFile(t, p.Repo, "providers:\n  teamwork:\n    assignee: someone-else\n    project_id: \"42\"\n")

	res, err := config.Load(p, teamwork())
	if err != nil {
		t.Fatal(err)
	}
	tw := res.Values["providers"].(map[string]any)["teamwork"].(map[string]any)
	if tw["assignee"] != "me" || tw["project_id"] != "42" {
		t.Errorf("teamwork = %v", tw)
	}
	if len(res.Warnings) != 1 {
		t.Fatalf("warnings = %v", res.Warnings)
	}
	w := res.Warnings[0]
	for _, part := range []string{"providers.teamwork.assignee", ".ai-workflow/task.local.yaml", "global task.yaml", "nerv-task migrate"} {
		if !strings.Contains(w, part) {
			t.Errorf("warning %q lacks %q", w, part)
		}
	}
}

func TestLoad_DefaultsSeedIsNotConfiguration(t *testing.T) {
	dir := t.TempDir()
	p := layered.Paths{Tool: "task", Global: filepath.Join(dir, "global.yaml")}
	writeFile(t, p.Global, "timer_store: g\ndefaults:\n  provider: teamwork\n")

	res, err := config.Load(p, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := res.Values["defaults"]; ok {
		t.Errorf("defaults leaked into values: %v", res.Values)
	}
	for key := range res.Sources {
		if strings.HasPrefix(key, "defaults") {
			t.Errorf("defaults leaked into sources: %s", key)
		}
	}
}

// fakeGit answers "git rev-parse --show-toplevel" with root.
type fakeGit struct{ root string }

func (f fakeGit) Run(_ context.Context, name string, args ...string) (string, string, int, error) {
	for _, a := range args {
		if a == "--show-toplevel" && f.root != "" {
			return f.root + "\n", "", 0, nil
		}
	}
	return "", "", 128, nil
}

func TestLayeredPaths_NotInitializedDropsRepoAndLocal(t *testing.T) {
	home, root := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(root, ".ai-workflow", "task.local.yaml"), "timer_store: stray\n")

	p, err := config.LayeredPaths(context.Background(), fakeGit{root}, home, "linux", root)
	if err != nil {
		t.Fatal(err)
	}
	if p.Repo != "" || p.Local != "" {
		t.Errorf("uninitialized repository kept repo/local: %+v", p)
	}
	if p.Global != config.UserPath(home, "linux") {
		t.Errorf("global = %q", p.Global)
	}
	if p.Root != filepath.Clean(root) {
		t.Errorf("root = %q", p.Root)
	}
}

func TestLayeredPaths_Initialized(t *testing.T) {
	home, root := t.TempDir(), t.TempDir()
	writeFile(t, config.RepoPath(root), "provider: x\n")

	p, err := config.LayeredPaths(context.Background(), fakeGit{root}, home, "linux", root)
	if err != nil {
		t.Fatal(err)
	}
	if p.Repo != filepath.Clean(config.RepoPath(root)) || p.Local != layered.LocalPath(filepath.Clean(root), "task") {
		t.Errorf("paths = %+v", p)
	}
	if !config.Initialized(root) {
		t.Error("Initialized = false with task.yaml present")
	}
	if config.Initialized(t.TempDir()) {
		t.Error("Initialized = true without task.yaml")
	}
}

func TestParseScope(t *testing.T) {
	for in, want := range map[string]layered.Layer{"global": layered.Global, "repo": layered.Repo, "local": layered.Local} {
		got, err := config.ParseScope(in)
		if err != nil || got != want {
			t.Errorf("ParseScope(%q) = %q, %v", in, got, err)
		}
	}
	_, err := config.ParseScope("x")
	if err == nil || err.Error() != `unknown scope "x": use global, repo or local` {
		t.Errorf("err = %v", err)
	}
}
