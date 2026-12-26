package main

import (
	"embed"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
)

//go:embed starter/common/.buckconfig starter/common/.gitignore starter/common/.clang-format starter/common/.clang-tidy
//go:embed starter/common/buck2 starter/common/PACKAGE starter/common/buck starter/common/vendor
//go:embed starter/common/app starter/common/math
//go:embed starter/clang/.buckconfig.d/compiler starter/gcc/.buckconfig.d/compiler
var starter embed.FS

func newProjectCommand() *cobra.Command {
	var gcc bool
	cmd := &cobra.Command{
		Use:   "new <directory>",
		Short: "Create a standalone Buck2 C++ project",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return newBuckProject(args[0], gcc, cmd.ErrOrStderr())
		},
	}
	cmd.Flags().BoolVar(&gcc, "gcc", false, "Select the GCC toolchain")
	return cmd
}

func newBuckProject(dir string, gcc bool, stderr io.Writer) error {
	if strings.TrimSpace(dir) == "" {
		return fmt.Errorf("expected a project directory")
	}
	dest, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(dest); err == nil {
		return fmt.Errorf("%s already exists", dir)
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := createProject(dest, gcc); err != nil {
		return err
	}
	if err := exec.Command("git", "init", "-q", dest).Run(); err != nil {
		fmt.Fprintln(stderr, "tine: warning: git init failed:", err)
	}
	fmt.Fprintf(stderr, "tine: created %s\n  cd %q\n  ./buck2 test //math:math\n  ./buck2 run //app:app -m release\n", dir, dir)
	return nil
}

// Stage beside the destination so an incomplete project never becomes visible.
func createProject(dest string, gcc bool) error {
	parent := filepath.Dir(dest)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(parent, ".tine-new-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	work := filepath.Join(stage, "project")
	preset := "clang"
	if gcc {
		preset = "gcc"
	}
	for _, layer := range []string{"starter/common", "starter/" + preset} {
		files, err := fs.Sub(starter, layer)
		if err != nil {
			return err
		}
		if err := os.CopyFS(work, files); err != nil {
			return fmt.Errorf("copying %s: %w", layer, err)
		}
	}
	if err := os.Chmod(filepath.Join(work, "buck2"), 0755); err != nil {
		return err
	}
	return os.Rename(work, dest)
}
