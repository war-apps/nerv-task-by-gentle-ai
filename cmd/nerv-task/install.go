package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/war-apps/nerv-kit-by-gentle-ai/runner"

	nervtask "github.com/war-apps/nerv-task-by-gentle-ai"
	"github.com/war-apps/nerv-task-by-gentle-ai/internal/config"
	"github.com/war-apps/nerv-task-by-gentle-ai/internal/install"
	"github.com/war-apps/nerv-task-by-gentle-ai/internal/version"
)

const installUsage = `Usage: nerv-task install [--with-teamwork] [--no-configure]

Materializes and registers the nerv-task plugin marketplace in Claude
Code: the task plugin, and the task-teamwork provider when
--with-teamwork is given. When nerv's own task@nerv or
task-teamwork@nerv plugin is enabled, this disables it (never touching
any other nerv plugin), so /task:* is not duplicated.

On a terminal, offers to run nerv-task configure's interactive wizard
once installed. --no-configure skips that offer entirely; without a
terminal, it prints how to run it later instead of prompting. When the
version being installed is the one already installed, the offer becomes
"Change the configuration? [y/N]" instead: the wizard runs only on a y.
`

func runInstall(args []string, stdout, stderr io.Writer) int {
	return runInstallWithOptions(args, stdout, stderr, defaultCLIOptions())
}

func runInstallWithOptions(args []string, stdout, stderr io.Writer, opts cliOptions) int {
	fs := flag.NewFlagSet("install", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	withTeamwork := fs.Bool("with-teamwork", false, "")
	noConfigure := fs.Bool("no-configure", false, "")
	if err := fs.Parse(args); err != nil {
		fmt.Fprint(stderr, installUsage)
		return 2
	}

	home, err := runner.HomeDir()
	if err != nil {
		fmt.Fprintf(stderr, "nerv-task install: %v\n", err)
		return 2
	}

	taskRunner := opts.Runner
	if taskRunner == nil {
		taskRunner = runner.ExecRunner{}
	}
	deps := install.Deps{
		Home:           home,
		SettingsPath:   filepath.Join(home, ".claude", "settings.json"),
		MarketplaceDir: filepath.Join(home, ".nerv-task", "marketplace"),
		CoreFS:         nervtask.CoreFS(),
		ExtensionsFS:   nervtask.ExtensionsFS(),
		Runner:         taskRunner,
		Now:            time.Now(),
		Stdout:         stdout,
		WithTeamwork:   *withTeamwork,
	}

	// Read before install.Install re-materializes the marketplace, so it is
	// the version the previous install left.
	installed := installedPluginVersion(deps.MarketplaceDir)

	result, err := install.Install(deps)
	if err != nil {
		fmt.Fprintf(stderr, "nerv-task install: %v\n", err)
		return 1
	}

	fmt.Fprintln(stdout, "nerv-task installed.")
	for _, id := range result.DisabledLegacyPlugins {
		fmt.Fprintf(stdout, "Disabled %s so /task:* is not duplicated with nerv-task's own plugin.\n", id)
	}

	// Before the configure offer, so the wizard reads the folded file.
	offerGlobalMigration(config.UserPath(home, goos()), stdout, opts)
	offerConfigure(home, installed, *noConfigure, stdout, stderr, opts)

	fmt.Fprintln(stdout, "Restart Claude Code for the change to take effect.")
	return 0
}

// offerConfigure is install's end-of-run configuration step: on a
// terminal (and unless --no-configure), asks whether to run nerv-task
// configure's interactive wizard right now; without a terminal, prints
// how to run it later instead of prompting. When installed (the version
// the previous install left) is the version being installed, it asks
// whether to change the configuration instead, defaulting to No.
func offerConfigure(home, installed string, noConfigure bool, stdout, stderr io.Writer, opts cliOptions) {
	if noConfigure {
		return
	}
	if opts.IsTerminal == nil || !opts.IsTerminal() || opts.Stdin == nil {
		fmt.Fprintln(stdout, "Run `nerv-task configure` to set your provider and personal settings.")
		return
	}

	current, err := version.PluginVersion(nervtask.CoreFS())
	sameVersion := err == nil && current == installed
	if sameVersion {
		fmt.Fprintf(stdout, "nerv-task %s is already installed. Change the configuration? [y/N]: ", current)
	} else {
		fmt.Fprint(stdout, "Run nerv-task configure now? [Y/n]: ")
	}
	line, _ := readAnswerLine(opts.Stdin)
	answer := strings.ToLower(strings.TrimSpace(line))
	if answer == "" && sameVersion {
		return
	}
	if answer != "" && answer != "y" && answer != "yes" {
		return
	}

	deps := buildConfigureDeps(home, stdout)
	runConfigureWizard(deps, opts.Stdin, stdout, stderr, "")
}

// installedPluginVersion is the version of the task plugin an earlier
// install materialized under marketplaceDir/plugin, or "" when there is
// none (or it cannot be read).
func installedPluginVersion(marketplaceDir string) string {
	v, err := version.PluginVersion(os.DirFS(filepath.Join(marketplaceDir, "plugin")))
	if err != nil {
		return ""
	}
	return v
}
