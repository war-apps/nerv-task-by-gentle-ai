# Configuration scopes — nerv-task (delivery step 3)

Objective: nerv-task's `task.yaml` resolves from the global, repository and local files; every save can target one of them; `migrate` offers the clean-up.
Branch: `feature/config-scopes` · Delivery: single PR to develop · Runner: `go test -count=1 ./...`
Plan: `docs/superpowers/plans/2026-12-15-config-scopes-task.md` · Design: nerv-gentle-ai `docs/superpowers/specs/2026-12-15-config-scopes-design.md`

## Specs

- S1. "quiero configurar un repo un poco diferente al global por eso" — "el config.yaml, task.yaml y release.yaml":
  - `.ai-workflow/task.yaml` and `.ai-workflow/task.local.yaml` override the global `task.yaml` key by key.
  - The global file is the base of every initialized repository.
- S2. "hagamos lo de los archivos .local, que el cli lo agregue al gitignore":
  - Saving to the local file adds `.ai-workflow/*.local.yaml*` to `.gitignore`.
  - Personal keys (`timer_store`, `stale_after_hours`, `rounding_minutes`, and the `scope: user` keys of a provider) are never read from the repository file.
- S3. "vamos por la segunda": a `repo` or `local` save needs an initialized repository (`task.yaml` exists).
- S4. The skill, `/task:setup` and the dispatcher read `nerv-task config show --json`. `configure` (`--set` and the wizard) offers the save scope.
- S5. "la migracion se debe ofrecer":
  - `nerv-task migrate [--user] [--dry-run]` moves personal keys out of the repository file, and moves `defaults:` into the top level of the global file.
  - It never runs silently.

## Tasks

| ID | Specs | Route | Status | Commit |
|---|---|---|---|---|
| T1 kit v0.2.0, rules, paths, Initialized | S1-S3 | inline | done | b0942e5 |
| T2 `config show` | S1, S2, S4 | inline | done | 605ac5c |
| T3 `configure --set --scope`, `--cwd` | S1-S3 | inline | done | 88ebbfb |
| T4 wizard scope | S3, S4 | inline | done | eb07c49, fix bac3889 |
| T5 `migrate` | S5 | inline | done | bfba8d7, fix 5f2d1f7 |
| T6 prose and docs | S4 | inline | done | 5ed880e |
| T7 gate, manual check, record | S1-S5 | inline | done | gate green, manual check in .assets/temp |

## Log

- L1 (2026-12-15, user): "sigamos con el paso 3". Earlier decisions are quoted in S1-S5.
- L2: Steps 1 (kit v0.2.0) and 2 (nerv PR #221, merged) are done. The route is inline (no writer trigger: the units depend on each other).
- L3 (incident, T2): the first `config show` tests set HOME and USERPROFILE but not AppData. On Windows, `aiworkflow.UserConfigDir` reads AppData, so the tests overwrote the real `%AppData%\ai-workflow\task.yaml`, which had no backup.
  - Fix: `newScopeWorld` now points AppData and XDG_CONFIG_HOME into the fake home. The full suite left the real file's mtime and md5 unchanged.
  - Recovery: a candidate was rebuilt by running `nerv migrate --user` on a copy of `config.yaml.bak-before-task-migration-20261116-143425` in `.assets/temp/.../recover`. The user approved ("si"); it was copied back. The test-written file was kept as `task.yaml.bak-test-leak-20261215`, and `configure --print` reads the restored file.
- L4 (2026-12-15): T1-T7 done. Security reviews fixed: repository saves refuse symlinked files (bac3889); migrate copies a repository value into task.local.yaml only on a per-key yes at a terminal, makes no repository backup and backs up an existing local file beside itself (5f2d1f7). Gate: gofmt clean, go vet clean, go test ./... green; the real global task.yaml stayed untouched across runs. Next: final whole-branch review.
- L5 (2026-12-15): final review (opus): C1 repository manifest could unmark personal keys, fixed cecc428; I1/I2 prose fixed d059872; 11 minors deferred (see final report). Gate green.
- L6 (2026-12-15): push security review: a repository could force-commit .ai-workflow/task.local.yaml and set anyone's personal keys. LayeredPaths now refuses a git-tracked local file (config show, configure, migrate exit 1). TestConfigShow_RefusesTrackedLocalFile RED→GREEN, suite green.
- L7 (2026-12-15): commit security review of the guard: it now fails closed (git error refuses), compares tracked names case-insensitively (TASK.LOCAL.YAML) and refuses a symlinked local file or .ai-workflow on read. TestCheckLocalUntracked_* RED→GREEN, suite green.
- L8 (2026-12-15): guard follow-up: git ls-files uses the :(icase) pathspec (a .AI-WORKFLOW directory variant is caught) and a .ai-workflow gitlink (submodule) counts as tracked. TestCheckLocalUntracked_DirectoryCaseVariantIsTracked and _GitlinkDirectoryIsTracked RED→GREEN, suite green.
