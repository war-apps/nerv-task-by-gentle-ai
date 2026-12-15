// Package configure implements `nerv-task configure`: printing and
// editing the global task.yaml, and the built-in (or opportunistically
// read) git settings the worktree offer uses.
package configure

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/war-apps/nerv-kit-by-gentle-ai/layered"
	"github.com/war-apps/nerv-kit-by-gentle-ai/runner"
	"github.com/war-apps/nerv-kit-by-gentle-ai/yamldoc"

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
	Git    GitSettings
	Now    func() time.Time
	Stdin  io.Reader
	Stdout io.Writer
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

// ErrPersonalInRepo refuses a personal key for the repository file: a
// committed file must never set anyone's personal settings.
var ErrPersonalInRepo = errors.New("personal key in the repository file")

// ErrNotInitialized refuses a repository or local save outside a
// repository initialized for nerv-task.
var ErrNotInitialized = errors.New("repository not initialized for nerv-task")

type personalError struct{ key string }

func (e personalError) Error() string {
	return e.key + " is personal: save it with --scope local or --scope global"
}

func (e personalError) Is(target error) bool { return target == ErrPersonalInRepo }

// topLevelKeys are the scalar keys --set accepts outside a provider, with
// their type; the first three are personal.
var topLevelKeys = map[string]string{
	"timer_store":       "string",
	"stale_after_hours": "int",
	"rounding_minutes":  "int",
	"provider":          "string",
	"ask_when_missing":  "bool",
	"subtasks_per_wave": "bool",
}

// Set is SetScoped on the global task.yaml at deps.GlobalPath.
func Set(deps Deps, kv string) (SetResult, error) {
	return SetScoped(deps, layered.Paths{Tool: config.Tool, Global: deps.GlobalPath}, layered.Global, kv)
}

// SetScoped parses "key=value" -- a top-level key (timer_store,
// stale_after_hours, rounding_minutes, provider, ask_when_missing,
// subtasks_per_wave) or "<provider>.<key>" for any key an installed
// provider declares -- validates its value against the key's type, and
// writes it to the file of scope, keeping the rest of that file byte for
// byte. A personal key is refused for the repository file
// (ErrPersonalInRepo); the repository and local files need an initialized
// repository (ErrNotInitialized). A repository write leaves no backup:
// git history is that file's backup.
func SetScoped(deps Deps, paths layered.Paths, scope layered.Layer, kv string) (SetResult, error) {
	key, value, ok := strings.Cut(kv, "=")
	if !ok {
		return SetResult{}, fmt.Errorf("invalid --set %q: want key=value", kv)
	}

	path, typ := key, topLevelKeys[key]
	if typ == "" {
		providerName, configKey, ok := strings.Cut(key, ".")
		if !ok {
			return SetResult{}, fmt.Errorf("unknown key %q", key)
		}
		m := deps.findProvider(providerName)
		if m == nil {
			return SetResult{}, fmt.Errorf("provider %q is not installed", providerName)
		}
		ck, ok := findConfigKey(m.Config, configKey)
		if !ok {
			return SetResult{}, fmt.Errorf("provider %s has no config key %q", providerName, configKey)
		}
		path, typ = "providers."+providerName+"."+configKey, ck.Type
	}
	typed, err := typedConfigValue(typ, value)
	if err != nil {
		return SetResult{}, fmt.Errorf("%s: %w", key, err)
	}

	rules := config.Rules(deps.Providers)
	if scope == layered.Repo && rules.Personal(strings.ToLower(path)) {
		return SetResult{}, personalError{key}
	}
	target := paths.Global
	if scope != layered.Global {
		if paths.Repo == "" {
			return SetResult{}, ErrNotInitialized
		}
		target = paths.Repo
		if scope == layered.Local {
			target = paths.Local
		}
	}

	result := SetResult{Key: key, New: fmt.Sprint(typed)}
	if existing, err := os.ReadFile(target); err == nil {
		result.Old, _ = yamldoc.Parse(string(existing)).Scalar(path)
	}
	backups := backupsOf(target)
	if _, err := layered.Save(context.Background(), deps.Runner, paths, scope, path, result.New, rules, deps.now()); err != nil {
		return SetResult{}, err
	}
	if scope == layered.Repo {
		for b := range backupsOf(target) {
			if !backups[b] {
				if err := os.Remove(b); err != nil {
					return SetResult{}, err
				}
			}
		}
	}
	return result, nil
}

// backupsOf lists the configure backups next to path.
func backupsOf(path string) map[string]bool {
	matches, _ := filepath.Glob(path + ".bak-configure-*")
	set := map[string]bool{}
	for _, m := range matches {
		set[m] = true
	}
	return set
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
