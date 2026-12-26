package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/spf13/cobra"
)

// Keep project-owned presets and tests intact when replacing vendored rule cells.
func newRulesCommand() *cobra.Command {
	var version string
	cmd := &cobra.Command{Use: "update-rules", Short: "Refresh clean Git-tracked buck/tine and buck/rules_cppm cells", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error {
		return withRules(version, cmd.ErrOrStderr(), func(checkout, tag, commit string) error {
			stage, err := os.MkdirTemp(".", ".tine-rules-*")
			if err != nil {
				return err
			}
			defer os.RemoveAll(stage)
			dest := filepath.Join(stage, "new")
			if err = createProject(dest, checkout, tag+"\n"+commit+"\n", false); err != nil {
				return err
			}
			return replaceRules(dest, stage)
		})
	}}
	cmd.Flags().StringVar(&version, "rules", "latest", "Stable rules_cppm tag")
	return cmd
}

func replaceRules(dest, stage string) error {
	for _, path := range []string{"buck", "buck/tine", "buck/rules_cppm"} {
		st, err := os.Lstat(path)
		if err != nil || !st.IsDir() {
			return fmt.Errorf("expected a vendored directory at %s", path)
		}
	}
	if err := exec.Command("git", "ls-files", "--error-unmatch", "--", "buck/tine", "buck/rules_cppm").Run(); err != nil {
		return fmt.Errorf("both rule cells must be tracked in Git")
	}
	changes, err := exec.Command("git", "status", "--porcelain", "--untracked-files=all", "--ignored", "--ignore-submodules=none", "--", "buck/tine", "buck/rules_cppm").Output()
	if err != nil || len(changes) > 0 {
		return fmt.Errorf("commit or move local files under buck/tine and buck/rules_cppm before updating")
	}
	var moved [][2]string
	move := func(from, to string) error {
		if err := os.Rename(from, to); err != nil {
			for i := len(moved) - 1; i >= 0; i-- {
				err = errors.Join(err, os.Rename(moved[i][1], moved[i][0]))
			}
			return err
		}
		moved = append(moved, [2]string{from, to})
		return nil
	}
	for _, name := range []string{"tine", "rules_cppm"} {
		cell := filepath.Join("buck", name)
		if err := move(cell, filepath.Join(stage, name)); err != nil {
			return err
		}
		if err := move(filepath.Join(dest, cell), cell); err != nil {
			return err
		}
	}
	return nil
}
