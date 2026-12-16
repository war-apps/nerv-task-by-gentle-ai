package main

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/war-apps/nerv-kit-by-gentle-ai/layered"
)

// offerGlobalMigration is install's and upgrade's clean-up offer: when the
// global task.yaml at path still has the defaults: block earlier versions
// wrote (no longer read), it lists what nerv-task migrate --user would do
// and, on a terminal, folds it into the top level only on a "y" (each
// conflicting key asked on its own); without a terminal it prints the
// command instead. It never changes the exit code: a failure is a warning.
func offerGlobalMigration(path string, stdout io.Writer, opts cliOptions) {
	plan, err := layered.FoldDefaults(path, time.Now(), true, nil)
	if err != nil {
		fmt.Fprintf(stdout, "Warning: cannot read %s for the defaults: clean-up: %v\n", path, err)
		return
	}
	if len(plan.Changes) == 0 {
		return
	}
	subject := fmt.Sprintf("Your global task.yaml (%s) still has a defaults: block, which is no longer read", path)
	if opts.IsTerminal == nil || !opts.IsTerminal() || opts.Stdin == nil {
		fmt.Fprintf(stdout, "%s: run nerv-task migrate --user --dry-run to see the steps, then nerv-task migrate --user.\n", subject)
		return
	}
	fmt.Fprintf(stdout, "%s:\n", subject)
	printMigrateChanges(stdout, plan)
	fmt.Fprint(stdout, "Fold it into the top level now? [y/N]: ")
	line, _ := readAnswerLine(opts.Stdin)
	if answer := strings.ToLower(strings.TrimSpace(line)); answer != "y" && answer != "yes" {
		fmt.Fprintln(stdout, "Not folded: run nerv-task migrate --user when you are ready.")
		return
	}
	rep, err := layered.FoldDefaults(path, time.Now(), false, foldAsk(stdout, opts))
	if err != nil {
		fmt.Fprintf(stdout, "Warning: nerv-task migrate --user: %v\n", err)
		return
	}
	fmt.Fprintf(stdout, "Folded %d key(s) into the top level of %s.\n", len(rep.Changes), path)
	if rep.Backup != "" {
		fmt.Fprintf(stdout, "Backup: %s\n", rep.Backup)
	}
}
