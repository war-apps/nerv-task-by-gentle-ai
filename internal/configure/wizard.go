package configure

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/war-apps/nerv-kit-by-gentle-ai/layered"

	"github.com/war-apps/nerv-task-by-gentle-ai/internal/config"
)

// WizardResult reports what RunWizard did.
type WizardResult struct {
	Changed   bool
	Backup    string
	ChangeLog []string
}

// RunWizard drives nerv-task configure's interactive wizard: for every
// known provider (deps.Providers: the embedded ones, plus any project
// provider), asks whether to enable it now, and for each enabled
// provider's scope: user keys, prompts with the manifest's prompt and
// current value or default (Enter keeps it). It then asks timer_store
// and stale_after_hours the same way, shows a diff of every changed
// key, and writes only on confirmation, in one write: to the global
// task.yaml, or, when deps.Scope or the answer to the scope question says
// so, to this repository's task.local.yaml.
//
// in is read one line at a time: a real terminal, or an --answers file
// (one answer per line). A genuinely exhausted reader before the wizard
// finishes returns ErrInputClosed and writes nothing -- a blank line is
// always "keep current", never treated the same as EOF.
func RunWizard(deps Deps, in io.Reader, out io.Writer) (WizardResult, error) {
	s := newSession(in, out)

	paths := deps.Paths
	if paths.Global == "" {
		paths = layered.Paths{Tool: config.Tool, Global: deps.GlobalPath}
	}
	scope := deps.Scope
	switch scope {
	case "":
		scope = layered.Global
		if deps.AskScope && paths.Repo != "" {
			chosen, err := s.scope(layered.Allowed(true, true))
			if err != nil {
				return WizardResult{}, err
			}
			scope = chosen
		}
	case layered.Repo:
		return WizardResult{}, fmt.Errorf("the wizard sets personal keys only: use --scope local or --scope global: %w", ErrPersonalInRepo)
	}
	if scope != layered.Global && paths.Repo == "" {
		return WizardResult{}, ErrNotInitialized
	}
	target := targetPath(paths, scope)

	// Prompts show the value in effect here: the three layers merged.
	resolved, err := config.Load(paths, deps.Providers)
	if err != nil {
		return WizardResult{}, err
	}
	current := func(path string) string {
		var v any = resolved.Values
		for _, seg := range strings.Split(path, ".") {
			m, ok := v.(map[string]any)
			if !ok {
				return ""
			}
			v = m[seg]
		}
		if v == nil {
			return ""
		}
		return fmt.Sprint(v)
	}

	fmt.Fprintln(out, "--- nerv-task configuration ---")
	fmt.Fprintf(out, "File: %s\n\n", target)

	var changeLog []string
	var items []setItem
	record := func(key, oldValue, newValue string) error {
		if newValue == oldValue {
			return nil
		}
		item, err := deps.parseItem(key, newValue)
		if err != nil {
			return err
		}
		items = append(items, item)
		changeLog = append(changeLog, fmt.Sprintf("%s: %s -> %s", key, dashIfEmpty(oldValue), dashIfEmpty(newValue)))
		return nil
	}

	timerStoreDefault := current("timer_store")
	if timerStoreDefault == "" {
		timerStoreDefault = config.DefaultTimerStore
	}
	newTimerStore, err := s.ask("Timer store path", timerStoreDefault)
	if err != nil {
		return WizardResult{}, err
	}
	if err := record("timer_store", timerStoreDefault, newTimerStore); err != nil {
		return WizardResult{}, err
	}

	staleCurrent := current("stale_after_hours")
	if staleCurrent == "" {
		staleCurrent = strconv.Itoa(config.DefaultStaleAfterHours)
	}
	staleAnswer, err := askTyped(s, "Stale timer threshold (hours)", "int", staleCurrent)
	if err != nil {
		return WizardResult{}, err
	}
	if err := record("stale_after_hours", staleCurrent, staleAnswer); err != nil {
		return WizardResult{}, err
	}

	fmt.Fprintln(out)
	fmt.Fprintln(out, "--- Providers ---")
	if len(deps.Providers) == 0 {
		fmt.Fprintln(out, "No task provider is embedded; nothing to configure.")
	}
	for _, m := range deps.Providers {
		configured, _ := resolvedMap(resolved.Values, "providers", m.Name)
		defaultEnable := len(deps.Providers) == 1 || len(configured) > 0
		enabled, err := s.yesNo(fmt.Sprintf("Enable %s?", m.Name), defaultEnable)
		if err != nil {
			return WizardResult{}, err
		}
		if !enabled {
			continue
		}
		fmt.Fprintln(out)
		fmt.Fprintf(out, "-- %s --\n", m.Name)
		for _, c := range m.Config {
			if c.Scope != "user" || !c.Scalar() {
				continue
			}
			old := current("providers." + m.Name + "." + c.Key)
			def := old
			if def == "" {
				def = c.Default
			}
			answer, err := askTyped(s, c.Prompt, c.Type, def)
			if err != nil {
				return WizardResult{}, err
			}
			if answer == def {
				continue
			}
			if err := record(m.Name+"."+c.Key, old, answer); err != nil {
				return WizardResult{}, err
			}
		}
	}

	fmt.Fprintln(out)
	if len(changeLog) == 0 {
		fmt.Fprintf(out, "No changes; %s left untouched.\n", target)
		return WizardResult{}, nil
	}
	fmt.Fprintln(out, "--- Summary ---")
	for _, c := range changeLog {
		fmt.Fprintf(out, "  %s\n", c)
	}
	write, err := s.yesNo(fmt.Sprintf("Write to %s?", target), true)
	if err != nil {
		return WizardResult{}, err
	}
	if !write {
		fmt.Fprintln(out, "Aborted; nothing written.")
		return WizardResult{ChangeLog: changeLog}, nil
	}

	_, backup, err := saveItems(deps, paths, scope, items)
	if err != nil {
		return WizardResult{}, err
	}
	if backup != "" {
		fmt.Fprintf(out, "Backup written: %s\n", backup)
	}
	fmt.Fprintf(out, "Written: %s\n", target)
	return WizardResult{Changed: true, Backup: backup, ChangeLog: changeLog}, nil
}

// resolvedMap walks values down keys to a mapping.
func resolvedMap(values map[string]any, keys ...string) (map[string]any, bool) {
	m := values
	for _, k := range keys {
		next, ok := m[k].(map[string]any)
		if !ok {
			return nil, false
		}
		m = next
	}
	return m, true
}

func dashIfEmpty(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
