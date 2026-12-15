// Package migrate implements `nerv-task migrate`: it moves task.yaml
// settings to the layer they belong in. In a repository, personal keys
// leave the committed task.yaml for the local task.local.yaml; in the
// global file (--user), the defaults: seed becomes the top level, which is
// the base of every initialized repository. Nothing runs unless the user
// runs the command, and --dry-run only reports.
package migrate

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/war-apps/nerv-kit-by-gentle-ai/atomicfile"
	"github.com/war-apps/nerv-kit-by-gentle-ai/layered"
	"github.com/war-apps/nerv-kit-by-gentle-ai/runner"

	"github.com/war-apps/nerv-task-by-gentle-ai/internal/config"
	"github.com/war-apps/nerv-task-by-gentle-ai/internal/provider"
)

// ErrNotInitialized refuses a repository migration outside a repository
// initialized for nerv-task.
var ErrNotInitialized = errors.New("repository not initialized for nerv-task")

// Action is what happened to one key.
type Action string

const (
	// Move moved the key to the layer it belongs in.
	Move Action = "move"
	// Drop removed a personal key from the repository file without copying
	// its value anywhere.
	Drop Action = "drop"
	// KeepLocal dropped a personal key from the repository file because
	// the local file already sets it.
	KeepLocal Action = "keep-local"
	// DropDuplicate dropped a defaults: key the top level already sets to
	// the same value.
	DropDuplicate Action = "drop-duplicate"
	// KeepTopLevel dropped a defaults: key whose top-level value differs
	// and was kept.
	KeepTopLevel Action = "keep-top-level"
	// UseDefaults replaced a top-level value with the defaults: one.
	UseDefaults Action = "use-defaults"
)

// Change is one key's outcome. From is the value that left its place; To
// is where it went, or the value kept instead.
type Change struct {
	Action Action `json:"action"`
	Key    string `json:"key"`
	From   string `json:"from"`
	To     string `json:"to"`
}

// Report lists a migration's changes, the files it wrote and the backup it
// took, if any.
type Report struct {
	Changes []Change `json:"changes"`
	Written []string `json:"written"`
	Backup  string   `json:"backup,omitempty"`
}

// writeFile writes the repository file; saveLocal writes the local file,
// backing up an existing one next to it. Tests replace them to fail a
// write.
var (
	writeFile = atomicfile.Write
	saveLocal = func(path string, data []byte, now time.Time) (string, error) {
		return atomicfile.Save(path, data, atomicfile.Options{Now: now, BackupSuffix: "bak-migrate-"})
	}
)

// Repo removes every personal key from the repository's task.yaml: a
// committed file must not set anyone's personal settings. The repository
// file is untrusted (anyone who can commit wrote it), so a value is copied
// into this user's task.local.yaml only when confirm says yes for it; a
// nil confirm (no terminal) copies nothing, and the report lists the
// dropped values so the user can set their own. A value the local file
// already sets is kept. The repository file gets no backup -- git history
// is its backup -- and an existing local file is backed up next to itself
// as task.local.yaml.bak-migrate-<ts>, which the local-file ignore rule
// covers. A failed write restores both files.
func Repo(ctx context.Context, r runner.Runner, p layered.Paths, manifests []*provider.Manifest, now time.Time, dryRun bool, confirm func(key, value string) (bool, error)) (Report, error) {
	if p.Repo == "" {
		return Report{}, ErrNotInitialized
	}
	if err := config.CheckRepoWrite(p.Root, p.Global, p.Repo, p.Local); err != nil {
		return Report{}, err
	}
	repoDoc, repoMap, _, err := load(p.Repo)
	if err != nil {
		return Report{}, err
	}
	rules := config.Rules(manifests)
	var personal [][]string
	collect(repoMap, nil, func(path []string) bool {
		return rules.Personal(strings.ToLower(strings.Join(path, ".")))
	}, &personal)
	if len(personal) == 0 {
		return Report{}, nil
	}

	localDoc, localMap, localExisted, err := load(p.Local)
	if err != nil {
		return Report{}, err
	}
	localName := filepath.ToSlash(filepath.Join(".ai-workflow", filepath.Base(p.Local)))
	var rep Report
	copied := false
	for _, path := range personal {
		key := strings.Join(path, ".")
		value := lookup(repoMap, path)
		switch kept := lookup(localMap, path); {
		case kept != nil:
			rep.Changes = append(rep.Changes, Change{KeepLocal, key, text(value), text(kept)})
		default:
			yes := false
			if confirm != nil && !dryRun {
				if yes, err = confirm(key, text(value)); err != nil {
					return Report{}, err
				}
			}
			if yes {
				put(localMap, path, value)
				copied = true
				rep.Changes = append(rep.Changes, Change{Move, key, text(value), localName})
			} else {
				rep.Changes = append(rep.Changes, Change{Drop, key, text(value), ""})
			}
		}
		remove(repoMap, path)
	}
	if dryRun {
		return rep, nil
	}

	originalRepo, err := os.ReadFile(p.Repo)
	if err != nil {
		return Report{}, err
	}
	if copied {
		if _, err := layered.EnsureIgnored(ctx, r, p.Root); err != nil {
			return Report{}, err
		}
	}
	if err := writeFile(p.Repo, encode(repoDoc, repoMap), 0o644); err != nil {
		return Report{}, err
	}
	rep.Written = []string{p.Repo}
	if copied {
		backup, err := saveLocal(p.Local, encode(localDoc, localMap), now)
		if err != nil {
			_ = writeFile(p.Repo, originalRepo, 0o644)
			if !localExisted {
				_ = os.Remove(p.Local)
			}
			return Report{}, fmt.Errorf("%w (the repository file was restored)", err)
		}
		if err := os.Chmod(p.Local, 0o600); err != nil {
			return Report{}, err
		}
		rep.Written = append(rep.Written, p.Local)
		rep.Backup = backup
	}
	return rep, nil
}

// User moves the global task.yaml's defaults: block into its top level and
// removes defaults:. Where both set a key to different values, ask decides
// (true keeps the defaults: value); a nil ask keeps the top-level value.
// The file is backed up as <file>.bak-migrate-<ts>.
func User(path string, now time.Time, dryRun bool, ask func(key, top, def string) (bool, error)) (Report, error) {
	doc, top, _, err := load(path)
	if err != nil {
		return Report{}, err
	}
	i := index(top, "defaults")
	if i < 0 {
		return Report{}, nil
	}
	var rep Report
	if defaults := top.Content[i+1]; defaults.Kind == yaml.MappingNode {
		if err := fold(top, defaults, nil, ask, &rep); err != nil {
			return Report{}, err
		}
	}
	top.Content = append(top.Content[:i], top.Content[i+2:]...)
	if dryRun {
		return rep, nil
	}
	backup, err := atomicfile.Save(path, encode(doc, top), atomicfile.Options{Now: now, BackupSuffix: "bak-migrate-"})
	if err != nil {
		return Report{}, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return Report{}, err
	}
	rep.Written, rep.Backup = []string{path}, backup
	return rep, nil
}

// fold merges the defaults mapping def into top, recursing where both hold
// a mapping.
func fold(top, def *yaml.Node, prefix []string, ask func(key, top, def string) (bool, error), rep *Report) error {
	for j := 0; j+1 < len(def.Content); j += 2 {
		k, v := def.Content[j], def.Content[j+1]
		path := append(append([]string{}, prefix...), k.Value)
		key := strings.Join(path, ".")
		i := index(top, k.Value)
		switch {
		case i < 0:
			top.Content = append(top.Content, k, v)
			rep.Changes = append(rep.Changes, Change{Move, key, "defaults." + key, key})
		case top.Content[i+1].Kind == yaml.MappingNode && v.Kind == yaml.MappingNode:
			if err := fold(top.Content[i+1], v, path, ask, rep); err != nil {
				return err
			}
		case text(top.Content[i+1]) == text(v):
			rep.Changes = append(rep.Changes, Change{DropDuplicate, key, "defaults." + key, key})
		default:
			useDefaults := false
			if ask != nil {
				var err error
				if useDefaults, err = ask(key, text(top.Content[i+1]), text(v)); err != nil {
					return err
				}
			}
			if useDefaults {
				rep.Changes = append(rep.Changes, Change{UseDefaults, key, text(top.Content[i+1]), text(v)})
				top.Content[i+1] = v
			} else {
				rep.Changes = append(rep.Changes, Change{KeepTopLevel, key, text(v), text(top.Content[i+1])})
			}
		}
	}
	return nil
}

// load parses path; a missing or empty file is an empty mapping.
func load(path string) (doc, mapping *yaml.Node, existed bool, err error) {
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, false, err
	}
	existed = err == nil
	doc = &yaml.Node{}
	if len(bytes.TrimSpace(data)) > 0 {
		if err := yaml.Unmarshal(data, doc); err != nil {
			return nil, nil, false, fmt.Errorf("parsing %s: %w", path, err)
		}
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		doc = &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}}}
	}
	mapping = doc.Content[0]
	if mapping.Kind != yaml.MappingNode {
		return nil, nil, false, fmt.Errorf("%s is not a mapping", path)
	}
	return doc, mapping, existed, nil
}

// encode renders doc with two-space indentation; an empty mapping is an
// empty file.
func encode(doc, mapping *yaml.Node) []byte {
	if len(mapping.Content) == 0 && mapping.HeadComment == "" && doc.HeadComment == "" {
		return nil
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	_ = enc.Encode(doc)
	_ = enc.Close()
	return buf.Bytes()
}

// collect appends to out every path under m that match reports, without
// descending below a match.
func collect(m *yaml.Node, prefix []string, match func([]string) bool, out *[][]string) {
	for j := 0; j+1 < len(m.Content); j += 2 {
		path := append(append([]string{}, prefix...), m.Content[j].Value)
		switch {
		case match(path):
			*out = append(*out, path)
		case m.Content[j+1].Kind == yaml.MappingNode:
			collect(m.Content[j+1], path, match, out)
		}
	}
}

// index is the position of key in mapping m's Content, or -1.
func index(m *yaml.Node, key string) int {
	for j := 0; j+1 < len(m.Content); j += 2 {
		if m.Content[j].Value == key {
			return j
		}
	}
	return -1
}

// lookup returns the value at path under m, or nil.
func lookup(m *yaml.Node, path []string) *yaml.Node {
	for i, seg := range path {
		j := index(m, seg)
		if j < 0 {
			return nil
		}
		if i == len(path)-1 {
			return m.Content[j+1]
		}
		if m = m.Content[j+1]; m.Kind != yaml.MappingNode {
			return nil
		}
	}
	return nil
}

// put sets path under m to value, creating mappings on the way.
func put(m *yaml.Node, path []string, value *yaml.Node) {
	for i, seg := range path {
		j := index(m, seg)
		if i == len(path)-1 {
			if j < 0 {
				m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: seg}, value)
			} else {
				m.Content[j+1] = value
			}
			return
		}
		if j < 0 || m.Content[j+1].Kind != yaml.MappingNode {
			next := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			if j < 0 {
				m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: seg}, next)
			} else {
				m.Content[j+1] = next
			}
			m = next
			continue
		}
		m = m.Content[j+1]
	}
}

// remove deletes path under m and every mapping it leaves empty.
func remove(m *yaml.Node, path []string) {
	j := index(m, path[0])
	if j < 0 {
		return
	}
	if len(path) > 1 {
		child := m.Content[j+1]
		if child.Kind != yaml.MappingNode {
			return
		}
		remove(child, path[1:])
		if len(child.Content) > 0 {
			return
		}
	}
	m.Content = append(m.Content[:j], m.Content[j+2:]...)
}

// text is a node's value as the report shows it.
func text(n *yaml.Node) string {
	if n == nil {
		return ""
	}
	if n.Kind == yaml.ScalarNode {
		return n.Value
	}
	out, err := yaml.Marshal(n)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
