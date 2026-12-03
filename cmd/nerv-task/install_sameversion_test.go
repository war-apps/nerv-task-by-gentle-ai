package main

import (
	"bytes"
	"strings"
	"testing"
)

const sameVersionPrompt = "is already installed. Change the configuration? [y/N]: "

// reinstall installs nerv-task once without configuring, then runs install
// again on the same home (the same version is now installed) with answers.
func reinstall(t *testing.T, answers string) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())

	var first, firstErr bytes.Buffer
	if code := runInstallWithOptions([]string{"--no-configure"}, &first, &firstErr, fakeInstallOptions(true, "")); code != 0 {
		t.Fatalf("first install code = %d, stderr = %q", code, firstErr.String())
	}

	var stdout, stderr bytes.Buffer
	if code := runInstallWithOptions(nil, &stdout, &stderr, fakeInstallOptions(true, answers)); code != 0 {
		t.Fatalf("second install code = %d, stderr = %q, stdout = %q", code, stderr.String(), stdout.String())
	}
	return stdout.String()
}

func TestRunInstall_SameVersion_DefaultAnswer_KeepsConfiguration(t *testing.T) {
	out := reinstall(t, "\n")

	if !strings.Contains(out, "nerv-task ") || !strings.Contains(out, sameVersionPrompt) {
		t.Errorf("stdout = %q, want the same-version prompt", out)
	}
	if strings.Contains(out, "Run nerv-task configure now?") {
		t.Error("the same-version prompt must replace the regular configure offer")
	}
	if strings.Contains(out, "nerv-task configuration") {
		t.Error("the default No must never run the wizard")
	}
}

func TestRunInstall_SameVersion_Yes_RunsWizard(t *testing.T) {
	out := reinstall(t, "y\n"+strings.Repeat("\n", 20))

	if !strings.Contains(out, sameVersionPrompt) {
		t.Errorf("stdout = %q, want the same-version prompt", out)
	}
	if !strings.Contains(out, "nerv-task configuration") {
		t.Errorf("stdout = %q, want the wizard banner after y", out)
	}
}

func TestRunInstall_FirstInstall_KeepsRegularOffer(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())

	var stdout, stderr bytes.Buffer
	if code := runInstallWithOptions(nil, &stdout, &stderr, fakeInstallOptions(true, "n\n")); code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Run nerv-task configure now? [Y/n]: ") {
		t.Errorf("stdout = %q, want the regular configure offer", stdout.String())
	}
	if strings.Contains(stdout.String(), sameVersionPrompt) {
		t.Error("a first install must not show the same-version prompt")
	}
}
