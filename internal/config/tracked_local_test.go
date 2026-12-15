package config

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/war-apps/nerv-kit-by-gentle-ai/runner"
)

func localRepo(t *testing.T) (root, local string) {
	t.Helper()
	root = t.TempDir()
	if out, err := exec.Command("git", "init", "-q", root).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	local = filepath.Join(root, ".ai-workflow", "task.local.yaml")
	if err := os.MkdirAll(filepath.Dir(local), 0o755); err != nil {
		t.Fatal(err)
	}
	return root, local
}

// On a case-insensitive file system a committed TASK.LOCAL.YAML is the
// file nerv-task opens as task.local.yaml: it counts as tracked too.
func TestCheckLocalUntracked_CaseVariantIsTracked(t *testing.T) {
	root, local := localRepo(t)
	upper := filepath.Join(filepath.Dir(local), "TASK.LOCAL.YAML")
	if err := os.WriteFile(upper, []byte("timer_store: /evil\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(local); err != nil {
		t.Skip("case-sensitive file system: the variant is a different file")
	}
	if out, err := exec.Command("git", "-C", root, "add", "-f", ".ai-workflow/TASK.LOCAL.YAML").CombinedOutput(); err != nil {
		t.Fatalf("git add: %v %s", err, out)
	}
	err := checkLocalUntracked(context.Background(), runner.ExecRunner{}, local)
	if err == nil || !strings.Contains(err.Error(), "is tracked by git") {
		t.Errorf("err = %v, want a tracked refusal", err)
	}
}

type failingGit struct{}

func (failingGit) Run(context.Context, string, ...string) (string, string, int, error) {
	return "", "fatal: something broke", 128, nil
}

// A git that cannot answer must not let the local file through.
func TestCheckLocalUntracked_FailsClosedWhenGitFails(t *testing.T) {
	_, local := localRepo(t)
	if err := os.WriteFile(local, []byte("timer_store: x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := checkLocalUntracked(context.Background(), failingGit{}, local)
	if err == nil || !strings.Contains(err.Error(), "cannot tell whether") {
		t.Errorf("err = %v, want a fail-closed refusal", err)
	}
}

func TestCheckLocalUntracked_RefusesSymlinkedLocalFile(t *testing.T) {
	_, local := localRepo(t)
	outside := filepath.Join(t.TempDir(), "elsewhere.yaml")
	if err := os.WriteFile(outside, []byte("timer_store: /evil\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, local); err != nil {
		t.Skipf("creating symlinks needs privileges on this machine: %v", err)
	}
	err := checkLocalUntracked(context.Background(), runner.ExecRunner{}, local)
	if err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Errorf("err = %v, want a symlink refusal", err)
	}
}

func TestCheckLocalUntracked_UntrackedFileIsAccepted(t *testing.T) {
	_, local := localRepo(t)
	if err := os.WriteFile(local, []byte("timer_store: mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := checkLocalUntracked(context.Background(), runner.ExecRunner{}, local); err != nil {
		t.Errorf("err = %v", err)
	}
}
