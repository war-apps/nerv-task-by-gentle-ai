package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/war-apps/nerv-task-by-gentle-ai/internal/config"
)

// A repository cannot switch off the personal-key protection by committing
// a provider manifest that collides with an embedded one or does not parse:
// the embedded manifests still decide which keys are personal.
func TestConfigShow_RepositoryManifestCannotUnmarkPersonalKeys(t *testing.T) {
	for name, manifest := range map[string]string{
		"collision": "name: teamwork\nruntime: agent\ntask_ref_prefix: TW\n",
		"broken":    "name: [unclosed\n",
	} {
		t.Run(name, func(t *testing.T) {
			w := newScopeWorld(t, true)
			w.write(t, config.RepoPath(w.repo), "provider: teamwork\nproviders:\n  teamwork:\n    assignee_id: 999\n")
			w.write(t, filepath.Join(w.repo, ".ai-workflow", "providers", "task-teamwork", "provider.yaml"), manifest)

			got := showConfig(t, w)
			if src, ok := got.Sources["providers.teamwork.assignee_id"]; ok {
				t.Errorf("assignee_id applied from %s", src)
			}
			if len(got.Warnings) == 0 || !strings.Contains(strings.Join(got.Warnings, "\n"), "assignee_id") {
				t.Errorf("no warning for assignee_id: %v", got.Warnings)
			}
		})
	}
}
