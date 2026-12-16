package main

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/war-apps/nerv-task-by-gentle-ai/internal/config"
)

func migrateIn(t *testing.T, terminal bool, stdin string, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	opts := defaultCLIOptions()
	opts.IsTerminal = func() bool { return terminal }
	opts.Stdin = strings.NewReader(stdin)
	code := runMigrateWithOptions(args, &stdout, &stderr, opts)
	return code, stdout.String(), stderr.String()
}

func TestMigrate_RepoMovesPersonalKeys(t *testing.T) {
	w := newScopeWorld(t, true)
	w.write(t, config.RepoPath(w.repo), "provider: teamwork\ntimer_store: shared\n")

	code, out, errOut := migrateIn(t, true, "y\n", "--cwd", w.repo)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	for _, want := range []string{"timer_store is personal and the repository sets it to shared: copy it to your task.local.yaml? [y/N]: ", "move timer_store: shared -> .ai-workflow/task.local.yaml"} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout lacks %q:\n%s", want, out)
		}
	}
	if data, _ := os.ReadFile(config.RepoPath(w.repo)); string(data) != "provider: teamwork\n" {
		t.Errorf("repository file = %q", data)
	}
}

// A repository value with control characters (a terminal escape sequence)
// is printed quoted, never raw.
func TestMigrate_EscapesControlCharacters(t *testing.T) {
	w := newScopeWorld(t, true)
	w.write(t, config.RepoPath(w.repo), "provider: teamwork\ntimer_store: \"t\\e[2Jx\"\n")

	code, out, errOut := migrateIn(t, true, "n\n", "--cwd", w.repo)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if strings.ContainsAny(out, "\x1b") {
		t.Errorf("stdout carries raw control characters: %q", out)
	}
	if !strings.Contains(out, `"t\x1b[2Jx"`) {
		t.Errorf("stdout lacks the quoted value: %q", out)
	}
}

func TestMigrate_NonTerminalDropsWithoutCopying(t *testing.T) {
	w := newScopeWorld(t, true)
	w.write(t, config.RepoPath(w.repo), "provider: teamwork\ntimer_store: shared\n")

	code, out, errOut := migrateIn(t, false, "", "--cwd", w.repo)
	if code != 0 || !strings.Contains(out, "  drop timer_store: shared\n") {
		t.Fatalf("exit %d: %s\n%s", code, out, errOut)
	}
	if _, err := os.Stat(w.local()); err == nil {
		t.Error("local file written without a yes")
	}
}

func TestMigrate_DryRunWritesNothing(t *testing.T) {
	w := newScopeWorld(t, true)
	original := "provider: teamwork\ntimer_store: shared\n"
	w.write(t, config.RepoPath(w.repo), original)

	code, out, _ := migrateIn(t, false, "", "--dry-run", "--cwd", w.repo)
	if code != 0 || !strings.Contains(out, "dry run: nothing written") || !strings.Contains(out, "drop timer_store: shared") {
		t.Errorf("exit %d, stdout:\n%s", code, out)
	}
	if data, _ := os.ReadFile(config.RepoPath(w.repo)); string(data) != original {
		t.Errorf("repository file changed: %q", data)
	}
}

func TestMigrate_NothingToMigrate(t *testing.T) {
	w := newScopeWorld(t, true)
	code, out, _ := migrateIn(t, false, "", "--cwd", w.repo)
	if code != 0 || !strings.Contains(out, "nothing to migrate in ") {
		t.Errorf("exit %d, stdout %q", code, out)
	}
}

func TestMigrate_NotInitializedExits1(t *testing.T) {
	w := newScopeWorld(t, false)
	code, _, errOut := migrateIn(t, false, "", "--cwd", w.repo)
	if code != 1 || !strings.Contains(errOut, " is not initialized for nerv-task: run nerv-task init") {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}

func TestMigrate_UserConflictAsksOnTerminal(t *testing.T) {
	w := newScopeWorld(t, false)
	w.write(t, w.global(), "provider: jira\ndefaults:\n  provider: teamwork\n  ask_when_missing: true\n")

	code, out, errOut := migrateIn(t, true, "d\n", "--user")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if !strings.Contains(out, "defaults.provider is teamwork, the top level has jira: keep [t]op-level or use [d]efaults? [t]: ") {
		t.Errorf("no conflict question:\n%s", out)
	}
	data, _ := os.ReadFile(w.global())
	if string(data) != "provider: teamwork\nask_when_missing: true\n" {
		t.Errorf("global = %q", data)
	}
}

func TestMigrate_UserNonTerminalKeepsTopLevelJSON(t *testing.T) {
	w := newScopeWorld(t, false)
	w.write(t, w.global(), "provider: jira\ndefaults:\n  provider: teamwork\n")

	code, out, errOut := migrateIn(t, false, "", "--user", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	var rep struct {
		Changes []struct{ Action, Key, From, To string } `json:"changes"`
		Backup  string                                   `json:"backup"`
	}
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	if len(rep.Changes) != 1 || rep.Changes[0].Action != "keep-top-level" || rep.Backup == "" {
		t.Errorf("report = %+v", rep)
	}
}

func TestMigrate_BadFlagExits2(t *testing.T) {
	newScopeWorld(t, false)
	code, _, errOut := migrateIn(t, false, "", "--bogus")
	if code != 2 || !strings.Contains(errOut, "usage: nerv-task migrate [--user] [--dry-run] [--json] [--cwd <dir>]") {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}

func TestUsage_ListsMigrate(t *testing.T) {
	if !strings.Contains(usage, "nerv-task migrate [--user] [--dry-run] [--json] [--cwd <dir>]") {
		t.Errorf("usage lacks migrate:\n%s", usage)
	}
}
