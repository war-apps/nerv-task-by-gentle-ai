# Configuration scopes for nerv-task — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** nerv-task's `task.yaml` resolves from the global, repository and local files, every `configure` save can target one of them, the prose reads the merged view from `nerv-task config show --json`, and `nerv-task migrate` offers to clean up old configuration.

**Architecture:** nerv-task has no run-time Go loader; the model reads the YAML from prose. This step adds the loader as a CLI surface: `internal/config/scope.go` wraps nerv-kit `layered` (v0.2.0) with nerv-task's rules: the static personal keys plus each installed provider's `scope: user` keys. `config show` prints the merged view. `configure --set` and the wizard write through `layered.Save` for every scope, so no write goes through the typed struct round-trip any more. `migrate` moves personal keys out of the repository file and `defaults:` into the top level of the global file.

**Tech Stack:** Go 1.x, nerv-kit `layered`, `yamldoc`, `atomicfile` and `runner`; `gopkg.in/yaml.v3` for migrate.

**Spec:** `D:\projectsSync\.future\nerv-gentle-ai\docs\superpowers\specs\2026-12-15-config-scopes-design.md` (delivery step 3). The step-2 precedent is nerv PR #221 (`internal/configure/scope.go`, `cmd/nerv/config_show.go`, `cmd/nerv/configure.go`).

## Global Constraints

- Layers, highest first: local `<repo>/.ai-workflow/task.local.yaml`, then repo `<repo>/.ai-workflow/task.yaml`, then global `config.UserPath(home, goos)`. Maps merge key by key; scalars and lists replace whole.
- Initialized repository: `<root>/.ai-workflow/task.yaml` exists. `repo` and `local` scopes need it. Otherwise the CLI prints `<dir> is not initialized for nerv-task: run nerv-task init` and exits 1.
- Personal keys are read from the local and global layers only:
  - `timer_store`, `stale_after_hours`, `rounding_minutes`;
  - `providers.<name>.<key>` for every discovered manifest key with `scope: user`.
- Ignore line: `.ai-workflow/*.local.yaml*`. It is written only on a confirmed local write.
- A `--scope` / wizard prompt uses the kit's `layered.AskScope` text: `Save to: [g]lobal, [r]epository (shared), [l]ocal (only me) [g]: `.
- A repository write leaves no `.bak`, because git history is its backup.
- Tests never touch the real home (`t.Setenv("HOME"/"USERPROFILE", t.TempDir())`) or the network. The git runner is faked where `layered` needs one.
- No `Co-Authored-By` lines and no AI attribution in commits. Commits are semantic.

## Review Focus

1. A repository `task.yaml` that sets a `scope: user` provider key (for example `providers.teamwork.assignee`). It must be ignored with a warning, never applied.
2. The wizard or `--set` writing the global file when it holds keys the old `GlobalConfig` struct did not know (top-level `provider`). Those keys must survive byte for byte.
3. `config show` outside an initialized repository, where a stray `task.local.yaml` exists. The global layer only.
4. `migrate --user` when `defaults.X` and top-level `X` disagree, on a non-terminal run. Keep the top level and report it.
5. `migrate` on a repository with nothing to move. Exit 0, "nothing to migrate", no backup directory, no `.gitignore` change.

---

### Task 1: Kit v0.2.0 and the scope rules

**Files:**
- Modify: `go.mod`, `go.sum` (nerv-kit `v0.2.0`)
- Create: `internal/config/scope.go`, `internal/config/scope_test.go`

**Interfaces:**
- Produces:
  - `config.Rules(manifests []*provider.Manifest) layered.Rules`. Personal covers the three static keys plus `providers.<name>.<key>` for `scope: user`, matched lower case. RepoOnly is nil.
  - `config.LayeredPaths(ctx, r runner.Runner, home, goos, cwd string) (layered.Paths, error)`. It calls `layered.Discover(..., "task", cwd)` and overrides `Global` with `UserPath(home, goos)`. When the repository is not initialized it clears `Repo` and `Local`.
  - `config.Initialized(root string) bool`.
  - `config.ParseScope(s string) (layered.Layer, error)`. The error reads `unknown scope "x": use global, repo or local`.
  - `config.Load(p layered.Paths, manifests) (layered.Resolved, error)`.

- [ ] Bump the kit and run `go build ./... && go test ./...`. Expected: green (v0.2.0 kept `runner`, `aiworkflow` and `atomicfile` compatible).
- [ ] Write the RED tests:
  - `TestRules_PersonalStaticAndProviderUserKeys`: `timer_store` and `providers.teamwork.assignee` are personal; `provider` and `providers.teamwork.project_id` (scope repo) are not.
  - `TestLoad_RepoPersonalIgnoredWithWarning`: the warning names `task.local.yaml`.
  - `TestLoad_LocalOverRepoOverGlobal`.
  - `TestLayeredPaths_NotInitializedDropsRepoAndLocal`.
  - `TestParseScope`.
- [ ] Implement the interfaces. Run them; expected PASS.
- [ ] Commit `feat(config): resolve task.yaml from global, repository and local layers`.

### Task 2: `nerv-task config show`

**Files:**
- Create: `cmd/nerv-task/config_show.go`, `cmd/nerv-task/config_show_test.go`
- Modify: `cmd/nerv-task/main.go` (`case "config":`; hidden, so not in `usage`)

**Interfaces:**
- Consumes: Task 1.
- Produces: `nerv-task config show [--json] [--cwd <dir>]`. It prints `layered.Resolved.JSON()` (`values`, `sources`, `warnings`, with secrets redacted). Without `--json` it prints the same JSON. Usage line: `usage: nerv-task config show [--json] [--cwd <dir>]`, which exits 2 on a bad flag or subcommand. Manifests come from `discoverProviders` (embedded plus the project's own providers), run with the `--cwd` root.

- [ ] Write the RED tests through `run([]string{"config","show","--json","--cwd",dir}, ...)`:
  - `TestConfigShow_MergesThreeLayers`: values and sources for one key per layer.
  - `TestConfigShow_RepoPersonalKeyWarns`.
  - `TestConfigShow_OutsideInitializedRepoGlobalOnly`: a stray local file is not read.
  - `TestConfigShow_BadSubcommandExits2`.
- [ ] Implement, run, and commit `feat(config): add nerv-task config show for the merged configuration`.

### Task 3: `configure --set --scope` and `--cwd`

**Files:**
- Modify: `internal/configure/configure.go` (`Set`), `cmd/nerv-task/configure.go` (flags and usage text)
- Create: `internal/configure/set_scope_test.go`, `cmd/nerv-task/configure_scope_test.go`
- Modify: `internal/config/config.go`. Delete `SaveGlobal` once Task 4 also stops using it; if any caller remains, delete it in Task 4.

**Interfaces:**
- `configure.Set(deps Deps, paths layered.Paths, scope layered.Layer, kv string) (SetResult, error)`.
- Accepted keys:
  - `timer_store` (string);
  - `stale_after_hours` and `rounding_minutes` (int);
  - `provider` (string);
  - `ask_when_missing` and `subtasks_per_wave` (bool);
  - `<provider>.<key>` for any manifest key, typed by `typedConfigValue`. It is written at `providers.<provider>.<key>`.
- Each accepted key is written with `layered.Save`.
- A `scope: repo` key is no longer refused in the global scope: the global file is now the base of every initialized repository.
- With `--scope repo`, a personal key is a refusal that exits 2: `<key> is personal: save it with --scope local or --scope global`.
- After a repository write, remove the backup `atomicfile` took. Its name is the path, then `.bak-configure-`, then the timestamp from `deps.now()`; read the exact format in `atomicfile.backup`.
- `--scope` without `--set` and outside the wizard exits 2: `--scope applies to --set and the interactive wizard`.
- `--cwd` is the directory the repository is discovered from (default: the process cwd).
- `--json` output gains `scope`.

- [ ] Write the RED tests:
  - `TestSet_ScopeLocalWritesLocalFileAndIgnore`;
  - `TestSet_ScopeRepoRefusesPersonalExit2`;
  - `TestSet_ScopeRepoLeavesNoBackup`;
  - `TestSet_RepoOrLocalOutsideInitializedRepoExit1`;
  - `TestSet_GlobalKeepsUnknownTopLevelKeys` (Review Focus 2);
  - `TestSet_GlobalAcceptsRepoKeyProvider`;
  - `TestSet_ProviderKeyTypeValidated`.
- [ ] Write the previous-behavior test `TestSet_DefaultScopeIsGlobal`: `--set timer_store=x` with no `--scope` writes the global file as before.
- [ ] Implement it, update `configureUsage` and the README CLI table, run the tests, and commit `feat(configure): save a key globally, in the repository or locally`.

### Task 4: The wizard asks where to save

**Files:**
- Modify: `internal/configure/wizard.go`, `cmd/nerv-task/configure.go`
- Create: `internal/configure/wizard_scope_test.go`

**Interfaces:**
- `RunWizard(deps Deps, paths layered.Paths, in io.Reader, out io.Writer)`.
- Every wizard key is personal. So inside an initialized repository on a terminal, it first asks `layered.AskScope(..., layered.Allowed(true, true), layered.Global)`, which offers global and local. Anywhere else, it saves globally without asking.
- `--answers` never asks.
- Each answered key is written with `layered.Save` in that scope. The `SaveGlobal` struct round-trip is removed.
- Prompt defaults are read from the merged view (`config.Load`), not the global file alone.

- [ ] Write the RED tests:
  - `TestWizard_InitializedRepoAsksScopeLocal`;
  - `TestWizard_OutsideRepoNeverAsks`;
  - `TestWizard_AnswersNeverAsk`;
  - `TestWizard_GlobalKeepsUnknownTopLevelKeys`.
- [ ] Implement it, delete `SaveGlobal` and run `go test ./...`. Commit `feat(configure): ask the save scope in the wizard`.

### Task 5: `nerv-task migrate [--user] [--dry-run]`

**Files:**
- Create: `internal/migrate/migrate.go`, `internal/migrate/migrate_test.go`, `cmd/nerv-task/migrate.go`, `cmd/nerv-task/migrate_test.go`
- Modify: `cmd/nerv-task/main.go` (`case "migrate":`, and add the line to `usage`)

**Interfaces:**
- `migrate.Repo(ctx, r, paths, manifests, now, dryRun) (Report, error)`.
  - Moves every personal key found in the repository file into the local file. A value the local file already holds wins, and the move is reported.
  - Ensures the ignore line.
  - Backs up both files to `<root>/.nerv/backups/migrate-<ts>/`, and on any failure restores every file.
  - Edits use `yaml.v3` nodes so that comments survive.
  - Needs an initialized repository: the same exit-1 message as Task 3.
- `migrate.User(path, now, dryRun, ask func(key, top, def string) (string, error)) (Report, error)`.
  - Moves each `defaults.<key>` leaf into the top level of the global file, then removes `defaults:`.
  - When a key differs, `ask` decides. A nil `ask` (non-terminal) keeps the top-level value and reports it.
  - The backup is `<file>.bak-migrate-<ts>`.
- `Report` is a list of `{Action, Key, From, To}` lines, printed as text, or as JSON with `--json`. `--dry-run` prints the report and writes nothing.
- Nothing to do prints `nothing to migrate` and exits 0, with no backup.

- [ ] Write the RED tests:
  - `TestRepo_MovesPersonalKeysToLocal`;
  - `TestRepo_LocalValueWins`;
  - `TestRepo_NothingToMigrate` (Review Focus 5);
  - `TestRepo_DryRunWritesNothing`;
  - `TestRepo_RollbackOnFailure`, which uses an unwritable local path;
  - `TestUser_MovesDefaultsToTopLevel`;
  - `TestUser_ConflictNonTerminalKeepsTopLevel` (Review Focus 4);
  - `TestUser_ConflictAsks`.
- [ ] Implement it, run the tests, and commit `feat(migrate): offer to move personal keys and defaults to their layers`.

### Task 6: Prose and docs

**Files:**
- Modify:
  - `plugin/task/skills/task/SKILL.md` §1 (lines 18-62)
  - `plugin/task/commands/setup.md`
  - `plugin/task/agents/dispatcher.md:20-24`
  - `plugin/extensions/task-teamwork/README.md:33-42`
  - `README.md` (CLI table and the Configuration section, lines 146-182)
  - `CHANGELOG.md` (Unreleased)
- Create: `config_scopes_prose_test.go`

- [ ] Write the RED prose tests:
  - `SKILL.md` contains `nerv-task config show --json`, `task.local.yaml` and `sources`, and no longer contains "global ignored".
  - `setup.md` contains `[g]lobal`, `[l]ocal` and `config show --json`. It still contains every substring `task_setup_prose_test.go` asserts.
  - `dispatcher.md` contains `config show --json`.
- [ ] Rewrite the prose:
  - §1 reads `config show --json` and stops merging files by hand. Activation is still "the repository `task.yaml` exists".
  - `/task:setup` asks the three-way save scope (no "shared" for a `scope: user` key), writes the chosen file and validates it with `config show --json`.
  - The README documents the layers, `config show`, `--scope`/`--cwd`, `migrate`, and the absence of a `.bak` for repository writes.
- [ ] Run the tests and commit `docs(config): read the merged configuration and offer the save scope`.

### Task 7: Gate, manual check, record

- [ ] Run `gofmt -l .` (expect empty), `go vet ./...`, and `go test -count=1 ./...`.
- [ ] Manual check: build the binary into `D:\projectsSync\.assets\temp\nerv-task-by-gentle-ai\2026-12-15\scopes\`. In a scratch git repository:
  - run `init --none`;
  - run `configure --set provider=x --scope repo`, then `--set timer_store=y --scope local`;
  - confirm `config show --json` sources and the `.gitignore` line;
  - run `migrate --dry-run`.
- [ ] Update `odd/tasks/config-scopes.md`, then commit `docs(odd): record configuration scopes for nerv-task`.
