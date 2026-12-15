package nervtask

import (
	"io/fs"
	"os"
	"strings"
	"testing"
)

func readCore(t *testing.T, path string) string {
	t.Helper()
	data, err := fs.ReadFile(CoreFS(), path)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return string(data)
}

// The skill reads the merged configuration from the CLI instead of
// merging the YAML files by hand, and names the three layers.
func TestTaskSkill_ReadsResolvedConfiguration(t *testing.T) {
	text := readCore(t, "skills/task/SKILL.md")
	assertContainsAll(t, "skills/task/SKILL.md", text,
		"nerv-task config show --json", "task.local.yaml", "`sources`", "`warnings`",
		"personal", "nerv-task migrate")
	for _, gone := range []string{"Any other key of the global file is ignored there", "The repository file always wins when it sets a key the global file also\nsets"} {
		if strings.Contains(text, gone) {
			t.Errorf("SKILL.md still says %q", gone)
		}
	}
}

// /task:setup asks where to save and validates the result through the
// merged view.
func TestTaskSetupCommand_OffersTheSaveScope(t *testing.T) {
	text := readCore(t, "commands/setup.md")
	assertContainsAll(t, "commands/setup.md", text,
		"[g]lobal", "[r]epository (shared)", "[l]ocal (only me)",
		"config show --json", "task.local.yaml", ".ai-workflow/*.local.yaml*")
}

func TestDispatcher_ReadsResolvedConfiguration(t *testing.T) {
	assertContainsAll(t, "agents/dispatcher.md", readCore(t, "agents/dispatcher.md"),
		"nerv-task config show --json")
}

func TestReadme_DocumentsScopes(t *testing.T) {
	data, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	assertContainsAll(t, "README.md", string(data),
		"task.local.yaml", "nerv-task config show --json", "--scope", "nerv-task migrate",
		".ai-workflow/*.local.yaml*", "no backup")
}
