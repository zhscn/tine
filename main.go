package main

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"
	"github.com/zhscn/tine/internal/tine"
)

func cli() *cobra.Command {
	root := &cobra.Command{Use: "tine", Short: "Manage and inspect Buck2 C++ workspaces", SilenceUsage: true, SilenceErrors: true}
	root.CompletionOptions.DisableDefaultCmd = true
	for _, spec := range []struct{ name, help string }{
		{"init", "Create tine.toml and ignore generated files"},
		{"remove", "Remove a direct dependency and sync"},
		{"add", "Add an exact dependency and sync"},
		{"lock", "Resolve the manifest without preparing cells"},
		{"sync", "Restore Buck2 cells from the lock or resolve a changed manifest"},
		{"update", "Refresh adapter revisions for the declared versions and sync"},
	} {
		var opts tine.Options
		var check bool
		cmd := &cobra.Command{Use: spec.name, Short: spec.help, Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error {
			op := spec.name
			if check {
				op = "check"
			}
			if op == "add" || op == "remove" {
				opts.Add = args[0]
			}
			return tine.Run(op, opts)
		}}
		if spec.name != "init" {
			cmd.Flags().StringVar(&opts.Registry, "registry", os.Getenv("TINE_REGISTRY"), "registry URL or directory (defaults to TINE_REGISTRY or tine.toml)")
			cmd.Flags().BoolVar(&opts.Offline, "offline", false, "use only cached and local files")
		}
		switch spec.name {
		case "remove":
			cmd.Use += " name"
			cmd.Args = cobra.ExactArgs(1)
		case "add":
			cmd.Use += " name@version"
			cmd.Args = cobra.ExactArgs(1)
			cmd.Flags().StringSliceVar(&opts.Products, "product", nil, "select a product instead of the default (repeatable)")
		case "lock":
			cmd.Flags().BoolVar(&check, "check", false, "validate the locked graph locally and fail on manifest changes")
		case "sync":
			cmd.Flags().BoolVar(&opts.Locked, "locked", false, "require an up-to-date lock and do not rewrite it")
		}
		root.AddCommand(cmd)
	}
	registry := &cobra.Command{Use: "registry", Short: "Maintain a static registry"}
	registry.AddCommand(&cobra.Command{Use: "build PORTS OUTPUT", Short: "Pack overlays and publish a local snapshot", Args: cobra.ExactArgs(2), RunE: func(_ *cobra.Command, args []string) error { return tine.BuildRegistry(args[0], args[1]) }})
	root.AddCommand(registry, newExplainCommand(), newAuditCommand(), newRulesCommand(), newProjectCommand(), newPrepareCommand(), newCompDBCommand(), newImpactCommand(), newModulesCommand(),
		checkCommand("fmt", "Format configured C++ sources"), checkCommand("lint", "Lint configured C++ targets"), checkCommand("check", "Check formatting and lint, or verify syntax"))
	return root
}

// Checks distinguish findings from failures to run the requested analysis.
var errFindings = errors.New("checks reported findings")

func run(args []string, stdout, stderr io.Writer) int {
	cmd := cli()
	cmd.SetOut(stdout)
	cmd.SetErr(stderr)
	cmd.SetArgs(args)
	if err := cmd.Execute(); err != nil {
		if errors.Is(err, errFindings) {
			return 1
		}
		fmt.Fprintln(stderr, "tine:", err)
		return 2
	}
	return 0
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}
