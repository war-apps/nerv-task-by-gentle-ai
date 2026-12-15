package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// TestMain points the user configuration directory into a throwaway
// directory for the whole package. On Windows it comes from AppData and
// elsewhere from XDG_CONFIG_HOME, not from HOME, so a test that only fakes
// HOME would otherwise read and write the real global task.yaml.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "nerv-task-cmd-test-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Setenv("AppData", filepath.Join(dir, "AppData", "Roaming"))
	os.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, ".config"))
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
