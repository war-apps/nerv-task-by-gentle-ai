package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/war-apps/nerv-task-by-gentle-ai/internal/config"
)

func configureIn(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	opts := defaultCLIOptions()
	opts.IsTerminal = func() bool { return false }
	code := runConfigureWithOptions(args, &stdout, &stderr, opts)
	return code, stdout.String(), stderr.String()
}

func TestConfigure_ScopeLocalWritesLocalFile(t *testing.T) {
	w := newScopeWorld(t, true)
	code, out, errOut := configureIn(t, "--set", "teamwork.assignee_id=7", "--scope", "local", "--cwd", w.repo)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if !strings.Contains(out, "teamwork.assignee_id: - -> 7 [local: ") {
		t.Errorf("stdout = %q", out)
	}
	data, err := os.ReadFile(w.local())
	if err != nil || !strings.Contains(string(data), "assignee_id: 7") {
		t.Errorf("local file = %q, %v", data, err)
	}
	if _, err := os.Stat(w.global()); err == nil {
		t.Error("global file written")
	}
}

func TestConfigure_ScopeRepoPersonalExits2(t *testing.T) {
	w := newScopeWorld(t, true)
	code, _, errOut := configureIn(t, "--set", "timer_store=x", "--scope", "repo", "--cwd", w.repo)
	if code != 2 {
		t.Errorf("exit %d, want 2", code)
	}
	if !strings.Contains(errOut, "timer_store is personal: save it with --scope local or --scope global") {
		t.Errorf("stderr = %q", errOut)
	}
}

func TestConfigure_ScopeRepoNotInitializedExits1(t *testing.T) {
	w := newScopeWorld(t, false)
	code, _, errOut := configureIn(t, "--set", "provider=x", "--scope", "repo", "--cwd", w.repo)
	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	if want := " is not initialized for nerv-task: run nerv-task init"; !strings.Contains(errOut, want) {
		t.Errorf("stderr = %q", errOut)
	}
	if _, err := os.Stat(filepath.Join(w.repo, ".gitignore")); err == nil {
		t.Error(".gitignore written for a refused save")
	}
}

func TestConfigure_ScopeWithoutSetExits2(t *testing.T) {
	w := newScopeWorld(t, true)
	code, _, errOut := configureIn(t, "--print", "--scope", "local", "--cwd", w.repo)
	if code != 2 || !strings.Contains(errOut, "--scope applies to --set and the interactive wizard") {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}

func TestConfigure_UnknownScopeExits2(t *testing.T) {
	w := newScopeWorld(t, true)
	code, _, errOut := configureIn(t, "--set", "provider=x", "--scope", "team", "--cwd", w.repo)
	if code != 2 || !strings.Contains(errOut, `unknown scope "team": use global, repo or local`) {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}

// Previous behavior: --set with no --scope writes the global file and
// prints "key: old -> new".
func TestConfigure_SetDefaultsToGlobal(t *testing.T) {
	w := newScopeWorld(t, true)
	code, out, errOut := configureIn(t, "--set", "timer_store=/t.json", "--cwd", w.repo)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if out != "timer_store: - -> /t.json\n" {
		t.Errorf("stdout = %q", out)
	}
	data, err := os.ReadFile(w.global())
	if err != nil || string(data) != "timer_store: /t.json\n" {
		t.Errorf("global = %q, %v", data, err)
	}
	if _, err := os.Stat(config.RepoPath(w.repo) + ".bak"); err == nil {
		t.Error("unexpected repository backup")
	}
}

func wizardIn(t *testing.T, stdin string, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	opts := defaultCLIOptions()
	opts.IsTerminal = func() bool { return true }
	opts.Stdin = strings.NewReader(stdin)
	code := runConfigureWithOptions(args, &stdout, &stderr, opts)
	return code, stdout.String(), stderr.String()
}

func TestConfigure_WizardOnTerminalAsksScope(t *testing.T) {
	w := newScopeWorld(t, true)
	code, out, errOut := wizardIn(t, "l\n/t.json\n"+strings.Repeat("\n", 30), "--cwd", w.repo)
	if code != 0 {
		t.Fatalf("exit %d: %s\n%s", code, errOut, out)
	}
	if !strings.Contains(out, "Save to: [g]lobal, [l]ocal (only me) [g]: ") {
		t.Errorf("no scope question:\n%s", out)
	}
	if data, err := os.ReadFile(w.local()); err != nil || !strings.Contains(string(data), "timer_store: /t.json") {
		t.Errorf("local file = %q, %v", data, err)
	}
}

func TestConfigure_WizardAnswersNeverAsksScope(t *testing.T) {
	w := newScopeWorld(t, true)
	answers := filepath.Join(t.TempDir(), "answers")
	if err := os.WriteFile(answers, []byte("/t.json\n"+strings.Repeat("\n", 30)), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := wizardIn(t, "", "--answers", answers, "--cwd", w.repo)
	if code != 0 {
		t.Fatalf("exit %d: %s\n%s", code, errOut, out)
	}
	if strings.Contains(out, "Save to:") {
		t.Errorf("asked the scope with --answers:\n%s", out)
	}
	if data, err := os.ReadFile(w.global()); err != nil || !strings.Contains(string(data), "timer_store: /t.json") {
		t.Errorf("global file = %q, %v", data, err)
	}
}

func TestConfigure_WizardScopeRepoExits2(t *testing.T) {
	w := newScopeWorld(t, true)
	code, _, errOut := wizardIn(t, "", "--scope", "repo", "--cwd", w.repo)
	if code != 2 || !strings.Contains(errOut, "the wizard sets personal keys only: use --scope local or --scope global") {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}
