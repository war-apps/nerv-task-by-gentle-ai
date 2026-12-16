package configure

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/war-apps/nerv-kit-by-gentle-ai/atomicfile"
	"github.com/war-apps/nerv-kit-by-gentle-ai/layered"
	"github.com/war-apps/nerv-kit-by-gentle-ai/yamldoc"

	"github.com/war-apps/nerv-task-by-gentle-ai/internal/config"
)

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

// topLevelKeys are the scalar keys configure accepts outside a provider,
// with their type.
var topLevelKeys = map[string]string{
	"timer_store":       "string",
	"stale_after_hours": "int",
	"rounding_minutes":  "int",
	"provider":          "string",
	"ask_when_missing":  "bool",
	"subtasks_per_wave": "bool",
}

// setItem is one validated key: its user-facing name, its dotted path in
// task.yaml and its value as written.
type setItem struct {
	key, path, value string
}

// parseItem validates key (a top-level key or "<provider>.<key>") and
// value against the key's type.
func (d Deps) parseItem(key, value string) (setItem, error) {
	path, typ := key, topLevelKeys[key]
	if typ == "" {
		providerName, configKey, ok := strings.Cut(key, ".")
		if !ok {
			return setItem{}, fmt.Errorf("unknown key %q", key)
		}
		m := d.findProvider(providerName)
		if m == nil {
			return setItem{}, fmt.Errorf("provider %q is not installed", providerName)
		}
		ck, ok := findConfigKey(m.Config, configKey)
		if !ok {
			return setItem{}, fmt.Errorf("provider %s has no config key %q", providerName, configKey)
		}
		path, typ = "providers."+providerName+"."+configKey, ck.Type
	}
	typed, err := typedConfigValue(typ, value)
	if err != nil {
		return setItem{}, fmt.Errorf("%s: %w", key, err)
	}
	return setItem{key: key, path: path, value: fmt.Sprint(typed)}, nil
}

// saveItems writes items to the file of scope in one write, keeping the
// rest of the file byte for byte, and reports each key's previous value in
// that file. A personal key is refused for the repository file
// (ErrPersonalInRepo) before anything is written; the repository and
// local files need an initialized repository (ErrNotInitialized); a local
// write first makes git ignore local files. An existing file is backed up
// once, except the repository file: git history is its backup. The global
// and local files, which hold personal keys, are written mode 0600.
func saveItems(deps Deps, paths layered.Paths, scope layered.Layer, items []setItem) (results []SetResult, backup string, err error) {
	rules := config.Rules(deps.Providers)
	target, mode := paths.Global, fs.FileMode(0o600)
	switch scope {
	case layered.Global:
	case layered.Repo, layered.Local:
		if paths.Repo == "" {
			return nil, "", ErrNotInitialized
		}
		if scope == layered.Repo {
			for _, it := range items {
				if rules.Personal(strings.ToLower(it.path)) {
					return nil, "", personalError{it.key}
				}
			}
			target, mode = paths.Repo, 0o644
		} else {
			target = paths.Local
		}
	default:
		return nil, "", fmt.Errorf("unknown scope %q", scope)
	}
	if scope != layered.Global {
		if err := config.CheckRepoWrite(paths.Root, paths.Global, target); err != nil {
			return nil, "", err
		}
	}

	existing, err := os.ReadFile(target)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, "", err
	}
	doc := yamldoc.Parse(string(existing))
	for _, it := range items {
		old, _ := doc.Scalar(it.path)
		results = append(results, SetResult{Key: it.key, Old: old, New: it.value})
		doc.SetScalar(it.path, it.value)
	}
	updated := doc.String()
	if len(existing) == 0 {
		// The editor separates an appended block from what precedes it;
		// a new file has nothing before it.
		updated = strings.TrimLeft(updated, "\r\n")
	}
	if updated == string(existing) {
		return results, "", nil
	}

	if scope == layered.Local {
		if _, err := layered.EnsureIgnored(context.Background(), deps.Runner, paths.Root); err != nil {
			return nil, "", err
		}
	}
	backup, err = atomicfile.Save(target, []byte(updated), atomicfile.Options{Now: deps.now(), BackupSuffix: "bak-configure-"})
	if err != nil {
		return nil, "", err
	}
	if err := os.Chmod(target, mode); err != nil {
		return nil, "", err
	}
	if scope == layered.Repo && backup != "" {
		if err := os.Remove(backup); err != nil {
			return nil, "", err
		}
		backup = ""
	}
	return results, backup, nil
}

// targetPath is the file scope writes.
func targetPath(paths layered.Paths, scope layered.Layer) string {
	switch scope {
	case layered.Repo:
		return paths.Repo
	case layered.Local:
		return paths.Local
	}
	return paths.Global
}
