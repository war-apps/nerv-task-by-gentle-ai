package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/war-apps/nerv-kit-by-gentle-ai/layered"
	"github.com/war-apps/nerv-kit-by-gentle-ai/runner"

	"github.com/war-apps/nerv-task-by-gentle-ai/internal/config"
)

const migrateUsage = "usage: nerv-task migrate [--user] [--dry-run] [--json] [--cwd <dir>]\n"

func runMigrate(args []string, stdout, stderr io.Writer) int {
	return runMigrateWithOptions(args, stdout, stderr, defaultCLIOptions())
}

// runMigrateWithOptions moves task.yaml settings to the layer they belong
// in: by default it removes this repository's personal keys from task.yaml,
// copying each to task.local.yaml only on the user's yes at a terminal
// (the repository file is untrusted); with --user, the global file's defaults: seed into its
// top level. --dry-run reports without writing.
func runMigrateWithOptions(args []string, stdout, stderr io.Writer, opts cliOptions) int {
	fs := flag.NewFlagSet("migrate", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	user := fs.Bool("user", false, "")
	dryRun := fs.Bool("dry-run", false, "")
	asJSON := fs.Bool("json", false, "")
	cwd := fs.String("cwd", "", "")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 {
		fmt.Fprint(stderr, migrateUsage)
		return 2
	}
	if opts.Runner == nil {
		opts.Runner = runner.ExecRunner{}
	}
	home, err := runner.HomeDir()
	if err != nil {
		fmt.Fprintf(stderr, "nerv-task migrate: %v\n", err)
		return 1
	}

	var (
		rep  layered.MigrateReport
		file string
	)
	if *user {
		file = config.UserPath(home, goos())
		rep, err = layered.FoldDefaults(file, time.Now(), *dryRun, foldAsk(stdout, opts))
	} else {
		dir := *cwd
		if dir == "" {
			if dir, err = os.Getwd(); err != nil {
				fmt.Fprintf(stderr, "nerv-task migrate: %v\n", err)
				return 1
			}
		}
		paths, perr := config.LayeredPaths(context.Background(), opts.Runner, home, goos(), dir)
		if perr != nil {
			fmt.Fprintf(stderr, "nerv-task migrate: %v\n", perr)
			return 1
		}
		file = paths.Repo
		var confirm func(key, value string) (bool, error)
		if opts.IsTerminal != nil && opts.IsTerminal() {
			confirm = func(key, value string) (bool, error) {
				fmt.Fprintf(stdout, "%s is personal and the repository sets it to %s: copy it to your task.local.yaml? [y/N]: ", terminalText(key), terminalText(value))
				line, ok := readAnswerLine(opts.Stdin)
				if !ok && strings.TrimSpace(line) == "" {
					return false, errors.New("input closed: nothing written")
				}
				answer := strings.ToLower(strings.TrimSpace(line))
				return answer == "y" || answer == "yes", nil
			}
		}
		rep, err = layered.MovePersonal(context.Background(), opts.Runner, paths, config.Rules(discoverProvidersAt(paths.Root)), time.Now(), *dryRun, confirm)
		if errors.Is(err, layered.ErrNotInitialized) {
			fmt.Fprintf(stderr, "nerv-task migrate: %s is not initialized for nerv-task: run nerv-task init\n", dir)
			return 1
		}
	}
	if err != nil {
		fmt.Fprintf(stderr, "nerv-task migrate: %v\n", err)
		return 1
	}

	if *asJSON {
		if rep.Changes == nil {
			rep.Changes = []layered.MigrateChange{}
		}
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(rep); err != nil {
			fmt.Fprintf(stderr, "nerv-task migrate: %v\n", err)
			return 1
		}
		return 0
	}
	if len(rep.Changes) == 0 {
		fmt.Fprintf(stdout, "nerv-task migrate: nothing to migrate in %s\n", file)
		return 0
	}
	fmt.Fprintf(stdout, "nerv-task migrate: %s\n", file)
	printMigrateChanges(stdout, rep)
	if *dryRun {
		fmt.Fprintln(stdout, "dry run: nothing written")
		return 0
	}
	if rep.Backup != "" {
		fmt.Fprintf(stdout, "Backup: %s\n", rep.Backup)
	}
	return 0
}

// foldAsk is the question a global fold asks, on a terminal, about a key
// whose defaults: value differs from the top-level one: true takes the
// defaults: value. Without a terminal it is nil, which keeps the top
// level.
func foldAsk(stdout io.Writer, opts cliOptions) func(key, top, def string) (bool, error) {
	if opts.IsTerminal == nil || !opts.IsTerminal() {
		return nil
	}
	return func(key, top, def string) (bool, error) {
		fmt.Fprintf(stdout, "defaults.%s is %s, the top level has %s: keep [t]op-level or use [d]efaults? [t]: ", terminalText(key), terminalText(def), terminalText(top))
		line, ok := readAnswerLine(opts.Stdin)
		if !ok && strings.TrimSpace(line) == "" {
			return false, errors.New("input closed: nothing written")
		}
		answer := strings.ToLower(strings.TrimSpace(line))
		return answer == "d" || answer == "defaults", nil
	}
}

// printMigrateChanges lists rep's changes, one per line, indented.
func printMigrateChanges(stdout io.Writer, rep layered.MigrateReport) {
	for _, c := range rep.Changes {
		if c.To == "" {
			fmt.Fprintf(stdout, "  %s %s: %s\n", c.Action, terminalText(c.Key), terminalText(c.From))
			continue
		}
		fmt.Fprintf(stdout, "  %s %s: %s -> %s\n", c.Action, terminalText(c.Key), terminalText(c.From), terminalText(c.To))
	}
}

// terminalText is s as it may be printed: quoted (its control characters
// escaped) when it holds any, so a repository's value never drives the
// user's terminal.
func terminalText(s string) string {
	for _, r := range s {
		if !unicode.IsPrint(r) && r != ' ' {
			return strconv.Quote(s)
		}
	}
	return s
}
