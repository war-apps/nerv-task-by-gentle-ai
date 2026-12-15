package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/war-apps/nerv-kit-by-gentle-ai/runner"

	nervtask "github.com/war-apps/nerv-task-by-gentle-ai"
	"github.com/war-apps/nerv-task-by-gentle-ai/internal/config"
	"github.com/war-apps/nerv-task-by-gentle-ai/internal/provider"
)

const configShowUsage = "usage: nerv-task config show [--json] [--cwd <dir>]\n"

// runConfig dispatches "nerv-task config <subcommand>". It is hidden from
// the short help: the skills and commands read it, users rarely do.
func runConfig(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "show" {
		fmt.Fprint(stderr, configShowUsage)
		return 2
	}
	return runConfigShow(args[1:], stdout, stderr, defaultCLIOptions())
}

// runConfigShow prints the merged task.yaml (global, repository and local
// layers) as JSON: values, the layer every leaf came from, and warnings
// for personal keys ignored in the repository file.
func runConfigShow(args []string, stdout, stderr io.Writer, opts cliOptions) int {
	fs := flag.NewFlagSet("config show", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Bool("json", true, "print JSON (the only format)")
	cwd := fs.String("cwd", "", "directory the repository is found from (default: the current one)")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 {
		fmt.Fprint(stderr, configShowUsage)
		return 2
	}

	home, err := runner.HomeDir()
	if err != nil {
		fmt.Fprintf(stderr, "nerv-task config show: %v\n", err)
		return 1
	}
	dir := *cwd
	if dir == "" {
		if dir, err = os.Getwd(); err != nil {
			fmt.Fprintf(stderr, "nerv-task config show: %v\n", err)
			return 1
		}
	}
	paths, err := config.LayeredPaths(context.Background(), opts.Runner, home, goos(), dir)
	if err != nil {
		fmt.Fprintf(stderr, "nerv-task config show: %v\n", err)
		return 1
	}
	resolved, err := config.Load(paths, discoverProvidersAt(paths.Root))
	if err != nil {
		fmt.Fprintf(stderr, "nerv-task config show: %v\n", err)
		return 1
	}
	out, err := resolved.JSON()
	if err != nil {
		fmt.Fprintf(stderr, "nerv-task config show: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, string(out))
	return 0
}

// discoverProvidersAt lists the embedded providers plus the repository's
// own under root (none when root is ""). The repository's manifests are
// untrusted: when they do not parse or collide with an embedded provider,
// it falls back to the embedded ones, so a committed manifest can never
// unmark an embedded provider's personal keys.
func discoverProvidersAt(root string) []*provider.Manifest {
	manifests, err := provider.Discover(nervtask.ExtensionsFS(), root)
	if err == nil {
		return manifests
	}
	embedded, _ := provider.DiscoverEmbedded(nervtask.ExtensionsFS())
	return embedded
}
