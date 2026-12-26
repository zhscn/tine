package main

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"
)

func cli() *cobra.Command {
	root := &cobra.Command{
		Use: "tine", Short: "Create and inspect Buck2 C++ projects",
		SilenceUsage: true, SilenceErrors: true,
	}
	root.CompletionOptions.DisableDefaultCmd = true
	root.AddCommand(
		newProjectCommand(), newPrepareCommand(), newCompDBCommand(),
		newImpactCommand(), newModulesCommand(), newExplainCommand(), newAuditCommand(),
		checkCommand("fmt", "Format configured C++ sources"),
		checkCommand("lint", "Lint configured C++ targets"),
		checkCommand("check", "Check formatting and lint, or verify syntax"),
	)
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
