package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/war-apps/nerv-task-by-gentle-ai/internal/config"
)

// globalWithDefaults fakes the home and the user configuration directory
// (each test its own) and writes the global task.yaml with text.
func globalWithDefaults(t *testing.T, text string) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("AppData", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	path := config.UserPath(home, runtime.GOOS)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func readText(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestRunInstall_OffersGlobalFold_YesFolds(t *testing.T) {
	path := globalWithDefaults(t, "timer_store: ~/t.json\ndefaults:\n  provider: teamwork\n")

	// Fold? -> y; "Run nerv-task configure now?" -> n.
	var stdout, stderr bytes.Buffer
	code := runInstallWithOptions(nil, &stdout, &stderr, fakeInstallOptions(true, "y\nn\n"))
	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, stderr.String())
	}
	out := stdout.String()
	for _, want := range []string{
		"Your global task.yaml (" + path + ") still has a defaults: block, which is no longer read:",
		"  move provider: defaults.provider -> provider",
		"Fold it into the top level now? [y/N]: ",
		"Backup: " + path + ".bak-migrate-",
		"Run nerv-task configure now? [Y/n]: ",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout lacks %q:\n%s", want, out)
		}
	}
	if got := readText(t, path); got != "timer_store: ~/t.json\nprovider: teamwork\n" {
		t.Errorf("global = %q", got)
	}
}

func TestRunInstall_OffersGlobalFold_ConflictAsks(t *testing.T) {
	path := globalWithDefaults(t, "provider: jira\ndefaults:\n  provider: teamwork\n")

	// Fold? -> y; the conflict -> d(efaults); configure -> n.
	var stdout, stderr bytes.Buffer
	if code := runInstallWithOptions(nil, &stdout, &stderr, fakeInstallOptions(true, "y\nd\nn\n")); code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "defaults.provider is teamwork, the top level has jira: keep [t]op-level or use [d]efaults? [t]: ") {
		t.Errorf("stdout lacks the conflict question:\n%s", stdout.String())
	}
	if got := readText(t, path); got != "provider: teamwork\n" {
		t.Errorf("global = %q", got)
	}
}

func TestRunInstall_OffersGlobalFold_DefaultIsNo(t *testing.T) {
	original := "defaults:\n  provider: teamwork\n"
	path := globalWithDefaults(t, original)

	var stdout, stderr bytes.Buffer
	if code := runInstallWithOptions(nil, &stdout, &stderr, fakeInstallOptions(true, "\nn\n")); code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Not folded: run nerv-task migrate --user when you are ready.") {
		t.Errorf("stdout = %q", stdout.String())
	}
	if readText(t, path) != original {
		t.Error("the global file changed without a yes")
	}
	if matches, _ := filepath.Glob(path + ".bak-*"); len(matches) != 0 {
		t.Errorf("backups = %v", matches)
	}
}

func TestRunInstall_OffersGlobalFold_NoTerminalPrintsHint(t *testing.T) {
	original := "defaults:\n  provider: teamwork\n"
	path := globalWithDefaults(t, original)

	var stdout, stderr bytes.Buffer
	if code := runInstallWithOptions(nil, &stdout, &stderr, fakeInstallOptions(false, "")); code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, stderr.String())
	}
	want := "Your global task.yaml (" + path + ") still has a defaults: block, which is no longer read: run nerv-task migrate --user --dry-run to see the steps, then nerv-task migrate --user."
	if !strings.Contains(stdout.String(), want) {
		t.Errorf("stdout lacks %q:\n%s", want, stdout.String())
	}
	if readText(t, path) != original {
		t.Error("the global file changed without a terminal")
	}
}

func TestRunInstall_NothingToFoldSaysNothing(t *testing.T) {
	globalWithDefaults(t, "provider: teamwork\n")

	var stdout, stderr bytes.Buffer
	if code := runInstallWithOptions(nil, &stdout, &stderr, fakeInstallOptions(true, "n\n")); code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, stderr.String())
	}
	if strings.Contains(stdout.String(), "defaults:") {
		t.Errorf("stdout mentions defaults: with nothing to fold:\n%s", stdout.String())
	}
	if !strings.Contains(stdout.String(), "Run nerv-task configure now? [Y/n]: ") {
		t.Errorf("the configure offer no longer follows:\n%s", stdout.String())
	}
}
