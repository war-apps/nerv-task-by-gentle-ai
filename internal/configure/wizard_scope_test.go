package configure_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/war-apps/nerv-kit-by-gentle-ai/layered"

	"github.com/war-apps/nerv-task-by-gentle-ai/internal/configure"
)

const scopePrompt = "Save to: [g]lobal, [l]ocal (only me) [g]: "

// wizardIn answers, in order: the scope (when asked), timer_store,
// stale_after_hours, "Enable teamwork?", assignee_id, and the final
// "Write?".
func runScopedWizard(t *testing.T, deps configure.Deps, answers string) string {
	t.Helper()
	var out bytes.Buffer
	if _, err := configure.RunWizard(deps, strings.NewReader(answers), &out); err != nil {
		t.Fatalf("RunWizard: %v\n%s", err, out.String())
	}
	return out.String()
}

func TestWizard_InitializedRepoAsksScopeLocal(t *testing.T) {
	deps, p := scopedRepo(t)
	deps.Paths, deps.AskScope = p, true

	out := runScopedWizard(t, deps, "l\n/t.json\n\n\n7\ny\n")
	if !strings.Contains(out, scopePrompt) {
		t.Errorf("no scope prompt:\n%s", out)
	}
	if got := read(t, p.Local); got != "timer_store: /t.json\nproviders:\n  teamwork:\n    assignee_id: 7\n" {
		t.Errorf("local file = %q", got)
	}
	if !strings.Contains(read(t, filepath.Join(p.Root, ".gitignore")), ".ai-workflow/*.local.yaml*") {
		t.Error(".gitignore lacks the local-file rule")
	}
	if _, err := os.Stat(p.Global); !errors.Is(err, os.ErrNotExist) {
		t.Error("global file written")
	}
}

func TestWizard_OutsideRepoNeverAsks(t *testing.T) {
	deps := testDeps(t)
	deps.AskScope = true

	out := runScopedWizard(t, deps, "/t.json\n\n\n7\ny\n")
	if strings.Contains(out, "Save to:") {
		t.Errorf("asked the scope outside a repository:\n%s", out)
	}
	if got := read(t, deps.GlobalPath); !strings.Contains(got, "timer_store: /t.json") {
		t.Errorf("global file = %q", got)
	}
}

func TestWizard_AnswersNeverAsk(t *testing.T) {
	deps, p := scopedRepo(t)
	deps.Paths = p // AskScope false: an --answers file or no terminal

	out := runScopedWizard(t, deps, "/t.json\n\n\n7\ny\n")
	if strings.Contains(out, "Save to:") {
		t.Errorf("asked the scope:\n%s", out)
	}
	if _, err := os.Stat(p.Local); err == nil {
		t.Error("local file written")
	}
	if !strings.Contains(read(t, deps.GlobalPath), "timer_store: /t.json") {
		t.Error("global file not written")
	}
}

func TestWizard_PresetScopeSkipsQuestion(t *testing.T) {
	deps, p := scopedRepo(t)
	deps.Paths, deps.AskScope, deps.Scope = p, true, layered.Local

	out := runScopedWizard(t, deps, "/t.json\n\n\n\ny\n")
	if strings.Contains(out, "Save to:") {
		t.Errorf("asked a preset scope:\n%s", out)
	}
	if !strings.Contains(read(t, p.Local), "timer_store: /t.json") {
		t.Error("local file not written")
	}
}

func TestWizard_RepoScopeRefused(t *testing.T) {
	deps, p := scopedRepo(t)
	deps.Paths, deps.Scope = p, layered.Repo

	var out bytes.Buffer
	_, err := configure.RunWizard(deps, strings.NewReader("/t.json\n\n\n\ny\n"), &out)
	if !errors.Is(err, configure.ErrPersonalInRepo) {
		t.Errorf("err = %v, want ErrPersonalInRepo", err)
	}
}

func TestWizard_GlobalKeepsUnknownTopLevelKeysAndOneBackup(t *testing.T) {
	deps := testDeps(t)
	original := "# mine\nprovider: teamwork\nfuture_key: keep\ntimer_store: a\n"
	if err := writeFile(deps.GlobalPath, original); err != nil {
		t.Fatal(err)
	}

	runScopedWizard(t, deps, "b\n24\n\n7\ny\n")
	want := "# mine\nprovider: teamwork\nfuture_key: keep\ntimer_store: b\nstale_after_hours: 24\nproviders:\n  teamwork:\n    assignee_id: 7\n"
	if got := read(t, deps.GlobalPath); got != want {
		t.Errorf("global file = %q, want %q", got, want)
	}
	backups, _ := filepath.Glob(deps.GlobalPath + ".bak-configure-*")
	if len(backups) != 1 {
		t.Errorf("backups = %v, want exactly one", backups)
	}
}

func TestWizard_PromptsShowMergedValue(t *testing.T) {
	deps, p := scopedRepo(t)
	deps.Paths = p
	if err := writeFile(p.Global, "timer_store: from-global\n"); err != nil {
		t.Fatal(err)
	}
	if err := writeFile(p.Local, "timer_store: from-local\n"); err != nil {
		t.Fatal(err)
	}

	out := runScopedWizard(t, deps, "\n\nn\n")
	if !strings.Contains(out, "Timer store path [from-local]: ") {
		t.Errorf("prompt does not show the merged value:\n%s", out)
	}
}
