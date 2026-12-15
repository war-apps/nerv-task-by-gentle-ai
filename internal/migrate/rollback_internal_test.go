package migrate

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/war-apps/nerv-kit-by-gentle-ai/atomicfile"
	"github.com/war-apps/nerv-kit-by-gentle-ai/layered"
	"github.com/war-apps/nerv-kit-by-gentle-ai/runner"

	"github.com/war-apps/nerv-task-by-gentle-ai/internal/config"
)

func TestRepo_RollbackOnFailure(t *testing.T) {
	root := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", root).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	p := layered.Paths{Tool: "task", Root: root, Global: filepath.Join(t.TempDir(), "task.yaml"),
		Repo: config.RepoPath(root), Local: layered.LocalPath(root, "task")}
	original := "provider: teamwork\ntimer_store: shared\n"
	if err := os.MkdirAll(filepath.Dir(p.Repo), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.Repo, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}

	// The repository file is written first; the local write then fails.
	writeFile = func(path string, data []byte, perm fs.FileMode) error {
		if path == p.Local {
			return errors.New("disk full")
		}
		return atomicfile.Write(path, data, perm)
	}
	t.Cleanup(func() { writeFile = atomicfile.Write })

	_, err := Repo(context.Background(), runner.ExecRunner{}, p, nil, time.Now(), false)
	if err == nil {
		t.Fatal("no error")
	}
	got, _ := os.ReadFile(p.Repo)
	if string(got) != original {
		t.Errorf("repository file not restored: %q", got)
	}
	if _, err := os.Stat(p.Local); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("local file left behind: %v", err)
	}
}
