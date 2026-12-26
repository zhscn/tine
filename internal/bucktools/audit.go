package bucktools

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
)

// Audit asks Buck2 for the selected binary and delegates ELF checks to clangup.
func (o Workspace) Audit(target string, flags []string) (bool, error) {
	result, err := o.selection(target, true)
	if err != nil {
		return false, err
	}
	artifact, err := o.artifact(result.Artifact)
	if err != nil {
		return false, err
	}
	args := []string{"audit"}
	if t := result.Runtime["triple"]; t != "" {
		args = append(args, "--target", t)
	}
	args = append(args, flags...)
	cmd := exec.Command("clangup", append(args, "--", artifact)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, o.Out, o.Err
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return false, nil
		}
		return false, fmt.Errorf("clangup audit: %w", err)
	}
	return true, nil
}
