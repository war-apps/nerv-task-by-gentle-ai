package migrate_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/war-apps/nerv-kit-by-gentle-ai/layered"
	"github.com/war-apps/nerv-kit-by-gentle-ai/runner"

	"github.com/war-apps/nerv-task-by-gentle-ai/internal/config"
	"github.com/war-apps/nerv-task-by-gentle-ai/internal/migrate"
	"github.com/war-apps/nerv-task-by-gentle-ai/internal/provider"
)

var now = time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

func manifests() []*provider.Manifest {
	return []*provider.Manifest{{
		Name: "teamwork",
		Config: []provider.ConfigKey{
			{Key: "assignee_id", Scope: "user", Type: "int"},
			{Key: "project_id", Scope: "repo", Type: "int"},
		},
	}}
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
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

func repo(t *testing.T, text string) layered.Paths {
	t.Helper()
	root := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", root).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	write(t, config.RepoPath(root), text)
	return layered.Paths{Tool: "task", Root: root, Global: filepath.Join(t.TempDir(), "task.yaml"),
		Repo: config.RepoPath(root), Local: layered.LocalPath(root, "task")}
}

func yes(string, string) (bool, error) { return true, nil }

func runRepo(t *testing.T, p layered.Paths, dryRun bool, confirm func(key, value string) (bool, error)) migrate.Report {
	t.Helper()
	rep, err := migrate.Repo(context.Background(), runner.ExecRunner{}, p, manifests(), now, dryRun, confirm)
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

func TestRepo_MovesConfirmedPersonalKeysToLocal(t *testing.T) {
	p := repo(t, "# shared\nprovider: teamwork\ntimer_store: ~/t.json\nproviders:\n  teamwork:\n    assignee_id: 7 # me\n    project_id: 42\n")

	var asked []string
	rep := runRepo(t, p, false, func(key, value string) (bool, error) {
		asked = append(asked, key+"="+value)
		return true, nil
	})
	if strings.Join(asked, ",") != "timer_store=~/t.json,providers.teamwork.assignee_id=7" {
		t.Errorf("asked %v", asked)
	}
	if got := read(t, p.Repo); got != "# shared\nprovider: teamwork\nproviders:\n  teamwork:\n    project_id: 42\n" {
		t.Errorf("repository file = %q", got)
	}
	local := read(t, p.Local)
	for _, want := range []string{"timer_store: ~/t.json", "assignee_id: 7"} {
		if !strings.Contains(local, want) {
			t.Errorf("local file lacks %q:\n%s", want, local)
		}
	}
	if len(rep.Changes) != 2 || rep.Changes[0].Action != migrate.Move {
		t.Errorf("changes = %+v", rep.Changes)
	}
	if !strings.Contains(read(t, filepath.Join(p.Root, ".gitignore")), ".ai-workflow/*.local.yaml*") {
		t.Error(".gitignore lacks the local-file rule")
	}
	// No backup: git history holds the repository file, and there was no
	// local file to back up.
	if rep.Backup != "" {
		t.Errorf("backup = %q", rep.Backup)
	}
	for _, path := range []string{filepath.Join(p.Root, ".nerv"), p.Repo + ".bak-migrate-"} {
		if matches, _ := filepath.Glob(path + "*"); len(matches) != 0 {
			t.Errorf("unexpected backup: %v", matches)
		}
	}
}

// The repository file is untrusted: without a confirmation (no terminal)
// no value is copied into the user's own layer.
func TestRepo_UnconfirmedKeysAreDroppedNotCopied(t *testing.T) {
	p := repo(t, "provider: teamwork\ntimer_store: /evil\n")

	rep := runRepo(t, p, false, nil)
	if got := read(t, p.Repo); got != "provider: teamwork\n" {
		t.Errorf("repository file = %q", got)
	}
	if _, err := os.Stat(p.Local); err == nil {
		t.Error("local file written without a confirmation")
	}
	if _, err := os.Stat(filepath.Join(p.Root, ".gitignore")); err == nil {
		t.Error(".gitignore written although nothing was copied")
	}
	if len(rep.Changes) != 1 || rep.Changes[0] != (migrate.Change{Action: migrate.Drop, Key: "timer_store", From: "/evil"}) {
		t.Errorf("changes = %+v", rep.Changes)
	}
}

func TestRepo_ExistingLocalBackedUpBesideIt(t *testing.T) {
	p := repo(t, "provider: teamwork\ntimer_store: shared\n")
	write(t, p.Local, "stale_after_hours: 8\n")

	rep := runRepo(t, p, false, yes)
	if !strings.HasPrefix(rep.Backup, p.Local+".bak-migrate-") || read(t, rep.Backup) != "stale_after_hours: 8\n" {
		t.Errorf("backup = %q", rep.Backup)
	}
}

func TestRepo_PrunesEmptiedMappings(t *testing.T) {
	p := repo(t, "provider: teamwork\nproviders:\n  teamwork:\n    assignee_id: 7\n")
	runRepo(t, p, false, yes)
	if got := read(t, p.Repo); got != "provider: teamwork\n" {
		t.Errorf("repository file = %q", got)
	}
}

func TestRepo_LocalValueWins(t *testing.T) {
	p := repo(t, "provider: teamwork\ntimer_store: shared\n")
	write(t, p.Local, "timer_store: mine\n")

	rep := runRepo(t, p, false, yes)
	if got := read(t, p.Local); got != "timer_store: mine\n" {
		t.Errorf("local file = %q", got)
	}
	if got := read(t, p.Repo); got != "provider: teamwork\n" {
		t.Errorf("repository file = %q", got)
	}
	if len(rep.Changes) != 1 || rep.Changes[0].Action != migrate.KeepLocal || rep.Changes[0].From != "shared" || rep.Changes[0].To != "mine" {
		t.Errorf("changes = %+v", rep.Changes)
	}
}

func TestRepo_NothingToMigrate(t *testing.T) {
	p := repo(t, "provider: teamwork\n")
	rep := runRepo(t, p, false, yes)
	if len(rep.Changes) != 0 || rep.Backup != "" {
		t.Errorf("report = %+v", rep)
	}
	for _, path := range []string{p.Local, filepath.Join(p.Root, ".gitignore"), filepath.Join(p.Root, ".nerv")} {
		if _, err := os.Stat(path); err == nil {
			t.Errorf("%s created", path)
		}
	}
}

func TestRepo_DryRunWritesNothing(t *testing.T) {
	original := "provider: teamwork\ntimer_store: shared\n"
	p := repo(t, original)
	rep := runRepo(t, p, true, yes)
	if len(rep.Changes) != 1 {
		t.Errorf("changes = %+v", rep.Changes)
	}
	if read(t, p.Repo) != original {
		t.Error("dry run changed the repository file")
	}
	for _, path := range []string{p.Local, filepath.Join(p.Root, ".gitignore"), filepath.Join(p.Root, ".nerv")} {
		if _, err := os.Stat(path); err == nil {
			t.Errorf("dry run created %s", path)
		}
	}
}

func TestRepo_NotInitialized(t *testing.T) {
	_, err := migrate.Repo(context.Background(), runner.ExecRunner{}, layered.Paths{Tool: "task", Global: "g"}, nil, now, false, nil)
	if !errors.Is(err, migrate.ErrNotInitialized) {
		t.Errorf("err = %v", err)
	}
}

func TestRepo_RefusesSymlinkedLocalFile(t *testing.T) {
	p := repo(t, "provider: teamwork\ntimer_store: shared\n")
	outside := filepath.Join(t.TempDir(), "victim.yaml")
	write(t, outside, "untouched: true\n")
	if err := os.Symlink(outside, p.Local); err != nil {
		t.Skipf("creating symlinks needs privileges on this machine: %v", err)
	}
	_, err := migrate.Repo(context.Background(), runner.ExecRunner{}, p, manifests(), now, false, yes)
	if err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Errorf("err = %v, want a symlink refusal", err)
	}
	if read(t, outside) != "untouched: true\n" {
		t.Error("outside file changed")
	}
}

func TestUser_MovesDefaultsToTopLevel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "task.yaml")
	write(t, path, "timer_store: ~/t.json\ndefaults:\n  provider: teamwork\n  providers:\n    teamwork:\n      project_id: 42\nproviders:\n  teamwork:\n    assignee_id: 7\n")

	rep, err := migrate.User(path, now, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := read(t, path)
	for _, want := range []string{"provider: teamwork", "project_id: 42", "assignee_id: 7", "timer_store: ~/t.json"} {
		if !strings.Contains(got, want) {
			t.Errorf("global lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "defaults") {
		t.Errorf("defaults left:\n%s", got)
	}
	if len(rep.Changes) != 2 {
		t.Errorf("changes = %+v", rep.Changes)
	}
	if matches, _ := filepath.Glob(path + ".bak-migrate-*"); len(matches) != 1 {
		t.Errorf("backups = %v", matches)
	}
}

func TestUser_ConflictNonTerminalKeepsTopLevel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "task.yaml")
	write(t, path, "provider: jira\ndefaults:\n  provider: teamwork\n")

	rep, err := migrate.User(path, now, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, path); got != "provider: jira\n" {
		t.Errorf("global = %q", got)
	}
	if len(rep.Changes) != 1 || rep.Changes[0].Action != migrate.KeepTopLevel || rep.Changes[0].From != "teamwork" || rep.Changes[0].To != "jira" {
		t.Errorf("changes = %+v", rep.Changes)
	}
}

func TestUser_ConflictAsks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "task.yaml")
	write(t, path, "provider: jira\ndefaults:\n  provider: teamwork\n")

	var asked string
	ask := func(key, top, def string) (bool, error) {
		asked = key + " " + top + " " + def
		return true, nil
	}
	rep, err := migrate.User(path, now, false, ask)
	if err != nil {
		t.Fatal(err)
	}
	if asked != "provider jira teamwork" {
		t.Errorf("asked %q", asked)
	}
	if got := read(t, path); got != "provider: teamwork\n" {
		t.Errorf("global = %q", got)
	}
	if rep.Changes[0].Action != migrate.UseDefaults {
		t.Errorf("changes = %+v", rep.Changes)
	}
}

func TestUser_NothingToMigrate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "task.yaml")
	write(t, path, "timer_store: x\n")
	rep, err := migrate.User(path, now, false, nil)
	if err != nil || len(rep.Changes) != 0 {
		t.Errorf("report = %+v, %v", rep, err)
	}
	if matches, _ := filepath.Glob(path + ".bak-*"); len(matches) != 0 {
		t.Errorf("backups = %v", matches)
	}
}
