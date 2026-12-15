package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/war-apps/nerv-kit-by-gentle-ai/layered"
	"github.com/war-apps/nerv-kit-by-gentle-ai/runner"

	"github.com/war-apps/nerv-task-by-gentle-ai/internal/config"
	"github.com/war-apps/nerv-task-by-gentle-ai/internal/configure"
	"github.com/war-apps/nerv-task-by-gentle-ai/internal/provider"
)

const configureUsage = `Usage: nerv-task configure [--print] [--json] [--set key=value] [--scope global|repo|local] [--cwd <dir>] [--answers <file>]

With no mode flag: on a terminal, runs the interactive wizard (pick
which providers to enable, then their personal settings, then
timer_store and stale_after_hours, with a diff and a confirmation
before writing); without a terminal, prints the current configuration
and how to set a key (no prompts).

--print            Print the global task.yaml: its config path, values,
                    defaults seed, known providers and git settings.
--json             Render --print as JSON instead of text.
--set key=value    Set one key: timer_store, stale_after_hours,
                    rounding_minutes, provider, ask_when_missing,
                    subtasks_per_wave, or a provider's key
                    (<provider>.<key>). May be given more than once.
--scope <scope>    Where --set and the wizard save: global (default, the
                    base of every repository), repo (this repository's
                    .ai-workflow/task.yaml, shared through git; never a
                    personal key) or local (this repository's
                    .ai-workflow/task.local.yaml, only you; added to
                    .gitignore). repo and local need a repository
                    initialized with nerv-task init.
--cwd <dir>        The repository --scope repo|local saves to (default:
                    the current directory).
--answers <file>   Drive the interactive wizard from a file instead of
                    a real terminal, one answer per line. A missing
                    file is treated as empty.
`

// stringList is a repeatable flag.Value, for --set.
type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }
func (s *stringList) Set(v string) error {
	*s = append(*s, v)
	return nil
}

func runConfigure(args []string, stdout, stderr io.Writer) int {
	return runConfigureWithOptions(args, stdout, stderr, defaultCLIOptions())
}

func runConfigureWithOptions(args []string, stdout, stderr io.Writer, opts cliOptions) int {
	fs := flag.NewFlagSet("configure", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	printFlag := fs.Bool("print", false, "")
	jsonFlag := fs.Bool("json", false, "")
	answersFlag := fs.String("answers", "", "")
	scopeFlag := fs.String("scope", "", "")
	cwdFlag := fs.String("cwd", "", "")
	var sets stringList
	fs.Var(&sets, "set", "")
	if err := fs.Parse(args); err != nil {
		fmt.Fprint(stderr, configureUsage)
		return 2
	}

	home, err := runner.HomeDir()
	if err != nil {
		fmt.Fprintf(stderr, "nerv-task configure: %v\n", err)
		return 2
	}
	if opts.Runner == nil {
		opts.Runner = runner.ExecRunner{}
	}
	deps := buildConfigureDeps(home, stdout)
	deps.Runner = opts.Runner

	scope := layered.Global
	if *scopeFlag != "" {
		if scope, err = config.ParseScope(*scopeFlag); err != nil {
			fmt.Fprintf(stderr, "nerv-task configure: %v\n", err)
			return 2
		}
		if len(sets) == 0 && (*printFlag || *jsonFlag) {
			fmt.Fprintln(stderr, "nerv-task configure: --scope applies to --set and the interactive wizard")
			return 2
		}
	}

	dir := *cwdFlag
	if dir == "" {
		if dir, err = os.Getwd(); err != nil {
			fmt.Fprintf(stderr, "nerv-task configure: %v\n", err)
			return 1
		}
	}
	paths, err := config.LayeredPaths(context.Background(), opts.Runner, home, goos(), dir)
	if err != nil {
		fmt.Fprintf(stderr, "nerv-task configure: %v\n", err)
		return 1
	}
	deps.Paths, deps.Scope = paths, layered.Layer(*scopeFlag)
	deps.Providers = discoverProvidersAt(paths.Root)

	if len(sets) > 0 {
		for _, kv := range sets {
			result, err := configure.SetScoped(deps, paths, scope, kv)
			switch {
			case errors.Is(err, configure.ErrPersonalInRepo):
				fmt.Fprintf(stderr, "nerv-task configure: %v\n", err)
				return 2
			case errors.Is(err, configure.ErrNotInitialized):
				fmt.Fprintf(stderr, "nerv-task configure: %s is not initialized for nerv-task: run nerv-task init\n", dir)
				return 1
			case err != nil:
				fmt.Fprintf(stderr, "nerv-task configure: %v\n", err)
				return 1
			}
			line := fmt.Sprintf("%s: %s -> %s", result.Key, orDash(result.Old), result.New)
			switch scope {
			case layered.Repo:
				line += fmt.Sprintf(" [repo: %s]", paths.Repo)
			case layered.Local:
				line += fmt.Sprintf(" [local: %s]", paths.Local)
			}
			fmt.Fprintln(stdout, line)
		}
	}

	flagMode := len(sets) > 0 || *printFlag || *jsonFlag
	if flagMode {
		if len(sets) > 0 && !*printFlag && !*jsonFlag {
			return 0
		}
		return printConfigure(deps, stdout, stderr, *jsonFlag)
	}

	// No mode flag: the interactive wizard, driven by --answers when
	// given, otherwise the real terminal; without either, print the
	// current configuration and how to set a key (no prompts).
	switch {
	case *answersFlag != "":
		in, err := openAnswersFile(*answersFlag)
		if err != nil {
			fmt.Fprintf(stderr, "nerv-task configure: %v\n", err)
			return 2
		}
		return runConfigureWizard(deps, in, stdout, stderr, dir)
	case opts.IsTerminal != nil && opts.IsTerminal():
		deps.AskScope = true
		return runConfigureWizard(deps, opts.Stdin, stdout, stderr, dir)
	default:
		if code := printConfigure(deps, stdout, stderr, false); code != 0 {
			return code
		}
		fmt.Fprintln(stdout, "\nstdin is not a terminal: set a key with --set key=value, or run on a terminal (or with --answers <file>) to configure interactively.")
		return 0
	}
}

// runConfigureWizard runs the interactive wizard against in, reporting
// ErrInputClosed (a genuinely exhausted reader, such as an --answers
// file that ran out) as a refusal that wrote nothing. A --scope the
// wizard cannot use exits 2 (repo: its keys are personal) or 1 (dir is
// not initialized).
func runConfigureWizard(deps configure.Deps, in io.Reader, stdout, stderr io.Writer, dir string) int {
	_, err := configure.RunWizard(deps, in, stdout)
	switch {
	case errors.Is(err, configure.ErrPersonalInRepo):
		fmt.Fprintf(stderr, "nerv-task configure: %v\n", err)
		return 2
	case errors.Is(err, configure.ErrNotInitialized):
		fmt.Fprintf(stderr, "nerv-task configure: %s is not initialized for nerv-task: run nerv-task init\n", dir)
		return 1
	case err != nil:
		fmt.Fprintf(stderr, "nerv-task configure: %v\n", err)
		return 1
	}
	return 0
}

// openAnswersFile reads path's whole content up front (small text
// files, one answer per line). A missing file is treated as an empty
// answers file -- never an error (mirrors nerv's own configure).
func openAnswersFile(path string) (io.Reader, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return strings.NewReader(""), nil
		}
		return nil, err
	}
	return bytes.NewReader(data), nil
}

func printConfigure(deps configure.Deps, stdout, stderr io.Writer, asJSON bool) int {
	out, err := configure.Print(deps)
	if err != nil {
		fmt.Fprintf(stderr, "nerv-task configure: %v\n", err)
		return 1
	}
	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(out); err != nil {
			fmt.Fprintf(stderr, "nerv-task configure: %v\n", err)
			return 1
		}
		return 0
	}
	printText(stdout, out)
	return 0
}

func buildConfigureDeps(home string, stdout io.Writer) configure.Deps {
	return configure.Deps{
		GlobalPath: config.UserPath(home, goos()),
		Providers:  discoverProviders(),
		Git:        resolveGit(home),
		Now:        time.Now,
		Stdout:     stdout,
	}
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func goos() string { return runtime.GOOS }

func discoverProviders() []*provider.Manifest {
	root, err := gitToplevel()
	if err != nil {
		root = ""
	}
	return discoverProvidersAt(root)
}

func resolveGit(home string) configure.GitSettings {
	root, err := gitToplevel()
	if err != nil {
		root = ""
	}
	got, err := configure.ReadNervGit(home, goos(), root)
	if err != nil {
		return configure.DefaultGit()
	}
	return got
}

func gitToplevel() (string, error) {
	out, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return "", err
	}
	return filepath.Clean(strings.TrimSpace(string(out))), nil
}

func printText(stdout io.Writer, out configure.PrintOutput) {
	fmt.Fprintf(stdout, "config_path: %s\n", out.ConfigPath)
	fmt.Fprintf(stdout, "timer_store: %s\n", orDash(out.Values.TimerStore))
	fmt.Fprintln(stdout, "providers:")
	for _, p := range out.Providers {
		fmt.Fprintf(stdout, "  - %s (task_ref_prefix %s)\n", p.Name, p.TaskRefPrefix)
		for _, c := range p.Config {
			fmt.Fprintf(stdout, "      %s.%s  scope=%s type=%s\n", p.Name, c.Key, c.Scope, c.Type)
		}
	}
	fmt.Fprintln(stdout, "git:")
	fmt.Fprintf(stdout, "  branch_pattern: %s\n", out.Git.BranchPattern)
	fmt.Fprintf(stdout, "  commit_ref_pattern: %s\n", out.Git.CommitRefPattern)
	fmt.Fprintf(stdout, "  worktree: %v\n", out.Git.Worktree)
	fmt.Fprintf(stdout, "  worktree_pattern: %s\n", out.Git.WorktreePattern)
	fmt.Fprintf(stdout, "  base_branch: %s\n", out.Git.BaseBranch)
}
