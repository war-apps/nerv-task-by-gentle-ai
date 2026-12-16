package configure_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/war-apps/nerv-kit-by-gentle-ai/layered"
	"github.com/war-apps/nerv-kit-by-gentle-ai/runner"

	"github.com/war-apps/nerv-task-by-gentle-ai/internal/config"
	"github.com/war-apps/nerv-task-by-gentle-ai/internal/configure"
)

// scopedRepo is an initialized git repository and its three task.yaml
// paths, with the global file in a temporary directory.
func scopedRepo(t *testing.T) (configure.Deps, layered.Paths) {
	t.Helper()
	root := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", root).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	if err := writeFile(config.RepoPath(root), "provider: teamwork\n"); err != nil {
		t.Fatal(err)
	}
	deps := testDeps(t)
	deps.Runner = runner.ExecRunner{}
	return deps, layered.Paths{
		Tool:   "task",
		Root:   root,
		Global: deps.GlobalPath,
		Repo:   config.RepoPath(root),
		Local:  layered.LocalPath(root, "task"),
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestSet_ScopeLocalWritesLocalFileAndIgnore(t *testing.T) {
	deps, p := scopedRepo(t)
	res, err := configure.SetScoped(deps, p, layered.Local, "teamwork.assignee_id=7")
	if err != nil {
		t.Fatal(err)
	}
	if res.New != "7" {
		t.Errorf("New = %q", res.New)
	}
	if got := read(t, p.Local); got != "providers:\n  teamwork:\n    assignee_id: 7\n" {
		t.Errorf("local file = %q", got)
	}
	if !strings.Contains(read(t, filepath.Join(p.Root, ".gitignore")), ".ai-workflow/*.local.yaml*") {
		t.Error(".gitignore lacks the local-file rule")
	}
	if _, err := os.Stat(p.Global); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("global file touched: %v", err)
	}
}

func TestSet_ScopeRepoRefusesPersonal(t *testing.T) {
	deps, p := scopedRepo(t)
	for _, kv := range []string{"timer_store=x", "teamwork.assignee_id=7"} {
		_, err := configure.SetScoped(deps, p, layered.Repo, kv)
		if !errors.Is(err, configure.ErrPersonalInRepo) {
			t.Errorf("%s: err = %v, want ErrPersonalInRepo", kv, err)
			continue
		}
		key, _, _ := strings.Cut(kv, "=")
		if want := key + " is personal: save it with --scope local or --scope global"; err.Error() != want {
			t.Errorf("err = %q, want %q", err, want)
		}
	}
	if got := read(t, p.Repo); got != "provider: teamwork\n" {
		t.Errorf("repository file changed: %q", got)
	}
}

func TestSet_ScopeRepoLeavesNoBackup(t *testing.T) {
	deps, p := scopedRepo(t)
	if _, err := configure.SetScoped(deps, p, layered.Repo, "teamwork.project_id=42"); err != nil {
		t.Fatal(err)
	}
	if got := read(t, p.Repo); got != "provider: teamwork\nproviders:\n  teamwork:\n    project_id: 42\n" {
		t.Errorf("repository file = %q", got)
	}
	entries, _ := os.ReadDir(filepath.Dir(p.Repo))
	for _, e := range entries {
		if strings.Contains(e.Name(), ".bak") {
			t.Errorf("backup left in the repository: %s", e.Name())
		}
	}
}

func TestSet_ScopeLocalKeepsBackup(t *testing.T) {
	deps, p := scopedRepo(t)
	if err := writeFile(p.Local, "timer_store: a\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := configure.SetScoped(deps, p, layered.Local, "timer_store=b"); err != nil {
		t.Fatal(err)
	}
	matches, _ := filepath.Glob(p.Local + ".bak-configure-*")
	if len(matches) != 1 {
		t.Errorf("local backups = %v, want one", matches)
	}
}

func TestSet_RepoOrLocalOutsideInitializedRepo(t *testing.T) {
	deps := testDeps(t)
	p := layered.Paths{Tool: "task", Global: deps.GlobalPath}
	for _, scope := range []layered.Layer{layered.Repo, layered.Local} {
		if _, err := configure.SetScoped(deps, p, scope, "provider=x"); !errors.Is(err, configure.ErrNotInitialized) {
			t.Errorf("%s: err = %v, want ErrNotInitialized", scope, err)
		}
	}
}

func TestSet_GlobalKeepsUnknownTopLevelKeys(t *testing.T) {
	deps := testDeps(t)
	original := "# my settings\nprovider: teamwork\nfuture_key: keep me\ntimer_store: a\n"
	if err := writeFile(deps.GlobalPath, original); err != nil {
		t.Fatal(err)
	}
	if _, err := configure.Set(deps, "timer_store=b"); err != nil {
		t.Fatal(err)
	}
	if got := read(t, deps.GlobalPath); got != strings.Replace(original, "timer_store: a", "timer_store: b", 1) {
		t.Errorf("global file = %q", got)
	}
}

func TestSet_GlobalAcceptsRepoKeys(t *testing.T) {
	deps := testDeps(t)
	for _, kv := range []string{"provider=teamwork", "ask_when_missing=true", "subtasks_per_wave=false", "teamwork.project_id=1"} {
		if _, err := configure.Set(deps, kv); err != nil {
			t.Errorf("%s: %v", kv, err)
		}
	}
	want := "provider: teamwork\nask_when_missing: true\nsubtasks_per_wave: false\nproviders:\n  teamwork:\n    project_id: 1\n"
	if got := read(t, deps.GlobalPath); got != want {
		t.Errorf("global file = %q, want %q", got, want)
	}
}

func TestSet_TypedValuesValidated(t *testing.T) {
	deps := testDeps(t)
	for _, kv := range []string{"ask_when_missing=maybe", "subtasks_per_wave=2", "stale_after_hours=soon", "teamwork.project_id=abc"} {
		if _, err := configure.Set(deps, kv); err == nil {
			t.Errorf("%s accepted", kv)
		}
	}
	if _, err := os.Stat(deps.GlobalPath); !errors.Is(err, os.ErrNotExist) {
		t.Error("a refused value wrote the global file")
	}
}

func TestSet_ReportsOldValueOfTargetFile(t *testing.T) {
	deps, p := scopedRepo(t)
	if err := writeFile(p.Local, "timer_store: old\n"); err != nil {
		t.Fatal(err)
	}
	res, err := configure.SetScoped(deps, p, layered.Local, "timer_store=new")
	if err != nil {
		t.Fatal(err)
	}
	if res.Old != "old" || res.New != "new" {
		t.Errorf("result = %+v", res)
	}
}

// A cloned repository must not redirect a save through a symlink: the
// local file, or the .ai-workflow directory itself, pointing elsewhere.
func TestSet_RefusesSymlinkedRepoFiles(t *testing.T) {
	deps, p := scopedRepo(t)
	outside := filepath.Join(t.TempDir(), "victim.yaml")
	if err := writeFile(outside, "untouched: true\n"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, p.Local); err != nil {
		t.Skipf("creating symlinks needs privileges on this machine: %v", err)
	}
	if _, err := configure.SetScoped(deps, p, layered.Local, "timer_store=x"); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Errorf("err = %v, want a symlink refusal", err)
	}
	if got := read(t, outside); got != "untouched: true\n" {
		t.Errorf("outside file = %q", got)
	}
}
