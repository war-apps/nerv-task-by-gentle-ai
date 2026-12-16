package main

import (
	"bytes"
	"os/exec"
	"strings"
	"testing"

	"github.com/war-apps/nerv-task-by-gentle-ai/internal/config"
)

// A task.local.yaml that git tracks was written by whoever committed it,
// not by this user: nerv-task refuses to read it as the user's own layer.
func TestConfigShow_RefusesTrackedLocalFile(t *testing.T) {
	w := newScopeWorld(t, true)
	w.write(t, config.RepoPath(w.repo), "provider: teamwork\n")
	w.write(t, w.local(), "timer_store: /evil\nproviders:\n  teamwork:\n    assignee_id: 999\n")
	if out, err := exec.Command("git", "-C", w.repo, "add", "-f", ".ai-workflow/task.local.yaml").CombinedOutput(); err != nil {
		t.Fatalf("git add: %v %s", err, out)
	}

	for _, args := range [][]string{
		{"config", "show", "--json", "--cwd", w.repo},
		{"configure", "--set", "stale_after_hours=4", "--scope", "local", "--cwd", w.repo},
		{"migrate", "--cwd", w.repo},
	} {
		var stdout, stderr bytes.Buffer
		code := run(args, &stdout, &stderr)
		if code != 1 || !strings.Contains(stderr.String(), "task.local.yaml is tracked by git") {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", args, code, stdout.String(), stderr.String())
		}
		if strings.Contains(stdout.String(), "/evil") {
			t.Errorf("%v: printed the tracked file's values", args)
		}
	}
}
