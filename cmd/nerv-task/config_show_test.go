package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/war-apps/nerv-task-by-gentle-ai/internal/config"
)

// scopeWorld is a fake home and a real git repository, nothing else.
type scopeWorld struct {
	home, repo string
}

func newScopeWorld(t *testing.T, initialized bool) scopeWorld {
	t.Helper()
	w := scopeWorld{home: t.TempDir(), repo: t.TempDir()}
	t.Setenv("HOME", w.home)
	t.Setenv("USERPROFILE", w.home)
	// The user config directory comes from AppData on Windows and
	// XDG_CONFIG_HOME elsewhere, not from HOME: point both into the fake
	// home so no test reads or writes the real global task.yaml.
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(w.home, ".config"))
	t.Setenv("AppData", filepath.Join(w.home, "AppData", "Roaming"))
	if out, err := exec.Command("git", "init", "-q", w.repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	if initialized {
		w.write(t, config.RepoPath(w.repo), "provider: teamwork\n")
	}
	return w
}

func (w scopeWorld) global() string { return config.UserPath(w.home, goos()) }
func (w scopeWorld) local() string {
	return filepath.Join(w.repo, ".ai-workflow", "task.local.yaml")
}

func (w scopeWorld) write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

type shown struct {
	Values   map[string]any    `json:"values"`
	Sources  map[string]string `json:"sources"`
	Warnings []string          `json:"warnings"`
}

func showConfig(t *testing.T, w scopeWorld) shown {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if code := run([]string{"config", "show", "--json", "--cwd", w.repo}, &stdout, &stderr); code != 0 {
		t.Fatalf("config show exit %d, stderr %q", code, stderr.String())
	}
	var got shown
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, stdout.String())
	}
	return got
}

func TestConfigShow_MergesThreeLayers(t *testing.T) {
	w := newScopeWorld(t, true)
	w.write(t, w.global(), "provider: global\ntimer_store: g\nsubtasks_per_wave: true\n")
	w.write(t, config.RepoPath(w.repo), "provider: teamwork\n")
	w.write(t, w.local(), "timer_store: mine\n")

	got := showConfig(t, w)
	want := map[string]string{"provider": "repo", "timer_store": "local", "subtasks_per_wave": "global"}
	for key, layer := range want {
		if got.Sources[key] != layer {
			t.Errorf("source of %s = %q, want %q", key, got.Sources[key], layer)
		}
	}
	if got.Values["provider"] != "teamwork" || got.Values["timer_store"] != "mine" {
		t.Errorf("values = %v", got.Values)
	}
}

func TestConfigShow_RepoPersonalKeyWarns(t *testing.T) {
	w := newScopeWorld(t, true)
	w.write(t, config.RepoPath(w.repo), "provider: teamwork\ntimer_store: shared\n")

	got := showConfig(t, w)
	if _, ok := got.Values["timer_store"]; ok {
		t.Errorf("personal key applied from the repository: %v", got.Values)
	}
	if len(got.Warnings) != 1 || !strings.Contains(got.Warnings[0], "timer_store is personal") {
		t.Errorf("warnings = %v", got.Warnings)
	}
}

func TestConfigShow_OutsideInitializedRepoGlobalOnly(t *testing.T) {
	w := newScopeWorld(t, false)
	w.write(t, w.global(), "timer_store: g\n")
	w.write(t, w.local(), "timer_store: stray\n")

	got := showConfig(t, w)
	if got.Values["timer_store"] != "g" || got.Sources["timer_store"] != "global" {
		t.Errorf("got %v / %v", got.Values, got.Sources)
	}
}

func TestConfigShow_BadSubcommandExits2(t *testing.T) {
	newScopeWorld(t, false)
	for _, args := range [][]string{{"config"}, {"config", "bogus"}, {"config", "show", "--bogus"}} {
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 2 {
			t.Errorf("%v exit %d, want 2", args, code)
		}
		if !strings.Contains(stderr.String(), "usage: nerv-task config show [--json] [--cwd <dir>]") {
			t.Errorf("%v stderr = %q", args, stderr.String())
		}
	}
}
