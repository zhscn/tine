package bucktools

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
)

// Audit uses one configured target for the output and the SDK closure. Passing
// the locked ABI directly keeps the audit independent of clangup's local index.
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
	var input []byte
	for _, pin := range result.Pins {
		if pin.Role != "sysroot" {
			continue
		}
		if pin.ABI == nil {
			return false, fmt.Errorf("%s has no ABI metadata, select a sysroot with sdk.abi", pin.Selector)
		}
		input, err = json.Marshal(pin.ABI)
		if err != nil {
			return false, err
		}
		args = append(args, "--abi-file", "-")
	}
	args = append(args, flags...)
	cmd := exec.Command("clangup", append(args, "--", artifact)...)
	cmd.Stdin = bytes.NewReader(input)
	cmd.Stdout, cmd.Stderr = o.Out, o.Err
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return false, nil
		}
		return false, fmt.Errorf("clangup audit: %w", err)
	}
	return true, nil
}
