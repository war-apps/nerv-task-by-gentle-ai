// Package configure implements `nerv-task configure`: printing and
// editing the global task.yaml, and the built-in (or opportunistically
// read) git settings the worktree offer uses.
package configure

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/war-apps/nerv-kit-by-gentle-ai/layered"
	"github.com/war-apps/nerv-kit-by-gentle-ai/runner"

	"github.com/war-apps/nerv-task-by-gentle-ai/internal/config"
	"github.com/war-apps/nerv-task-by-gentle-ai/internal/provider"
)

// Deps bundles what Print and Set need: the global task.yaml path, the
// discovered provider manifests (for listing and --set validation), and
// the repository's git settings.
type Deps struct {
	GlobalPath string
	Providers  []*provider.Manifest
	// Runner runs git for the local file's ignore rule.
	Runner runner.Runner
	// Paths are task.yaml's three files for the wizard; zero means the
	// global file at GlobalPath only.
	Paths layered.Paths
	// Scope is where the wizard saves; "" asks when AskScope is set and
	// Paths has a repository, and otherwise saves globally.
	Scope layered.Layer
	// AskScope lets the wizard ask where to save: a real terminal, never
	// an --answers file.
	AskScope bool
	Git      GitSettings
	Now      func() time.Time
	Stdin    io.Reader
	Stdout   io.Writer
}

func (d Deps) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

func (d Deps) findProvider(name string) *provider.Manifest {
	for _, m := range d.Providers {
		if m.Name == name {
			return m
		}
	}
	return nil
}

// ProviderSummary is one provider's config schema, as --print reports it.
type ProviderSummary struct {
	Name          string               `json:"name"`
	TaskRefPrefix string               `json:"task_ref_prefix"`
	Config        []provider.ConfigKey `json:"config"`
}

// PrintOutput is the result of `nerv-task configure --print`.
type PrintOutput struct {
	ConfigPath string              `json:"config_path"`
	Values     config.GlobalConfig `json:"values"`
	Defaults   config.RepoConfig   `json:"defaults"`
	Providers  []ProviderSummary   `json:"providers"`
	Git        GitSettings         `json:"git"`
}

// Print reads the global task.yaml and reports its values, its defaults
// seed, every known provider's config schema, and the resolved git
// settings.
func Print(deps Deps) (PrintOutput, error) {
	values, _, err := config.LoadGlobal(deps.GlobalPath)
	if err != nil {
		return PrintOutput{}, err
	}
	out := PrintOutput{
		ConfigPath: deps.GlobalPath,
		Values:     values,
		Git:        deps.Git,
	}
	if out.Git == (GitSettings{}) {
		out.Git = DefaultGit()
	}
	if values.Defaults != nil {
		out.Defaults = *values.Defaults
	}
	for _, m := range deps.Providers {
		out.Providers = append(out.Providers, ProviderSummary{
			Name:          m.Name,
			TaskRefPrefix: m.TaskRefPrefix,
			Config:        m.Config,
		})
	}
	return out, nil
}

// SetResult reports one `--set key=value` mutation.
type SetResult struct {
	Key string
	Old string
	New string
}

// Set is SetScoped on the global task.yaml at deps.GlobalPath.
func Set(deps Deps, kv string) (SetResult, error) {
	return SetScoped(deps, layered.Paths{Tool: config.Tool, Global: deps.GlobalPath}, layered.Global, kv)
}

// SetScoped parses "key=value" -- a top-level key (timer_store,
// stale_after_hours, rounding_minutes, provider, ask_when_missing,
// subtasks_per_wave) or "<provider>.<key>" for any key an installed
// provider declares -- validates its value against the key's type, and
// writes it to the file of scope (see saveItems).
func SetScoped(deps Deps, paths layered.Paths, scope layered.Layer, kv string) (SetResult, error) {
	key, value, ok := strings.Cut(kv, "=")
	if !ok {
		return SetResult{}, fmt.Errorf("invalid --set %q: want key=value", kv)
	}
	item, err := deps.parseItem(key, value)
	if err != nil {
		return SetResult{}, err
	}
	results, _, err := saveItems(deps, paths, scope, []setItem{item})
	if err != nil {
		return SetResult{}, err
	}
	return results[0], nil
}

func findConfigKey(keys []provider.ConfigKey, key string) (provider.ConfigKey, bool) {
	for _, k := range keys {
		if k.Key == key {
			return k, true
		}
	}
	return provider.ConfigKey{}, false
}

func typedConfigValue(typ, value string) (any, error) {
	switch typ {
	case "int":
		n, err := strconv.Atoi(value)
		if err != nil {
			return nil, fmt.Errorf("%q is not a valid int", value)
		}
		return n, nil
	case "bool":
		b, err := strconv.ParseBool(value)
		if err != nil {
			return nil, fmt.Errorf("%q is not a valid bool", value)
		}
		return b, nil
	default:
		return value, nil
	}
}
