package bucktools

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/zhscn/tine/internal/tine"
)

type runtimeReport struct {
	Target      string            `json:"target"`
	Runtime     map[string]string `json:"runtime"`
	Constraints map[string]string `json:"constraints"`
	Projected   map[string]string `json:"projected,omitempty"`
	Removed     map[string]string `json:"removed,omitempty"`
	Seed        string            `json:"seed,omitempty"`
	Pins        []tine.SDKPin     `json:"inputs,omitempty"`
}

type selection struct {
	runtimeReport
	Archives []string `json:"archives"`
	Artifact string   `json:"artifact"`
}

func (o Workspace) selection(target string, audit bool) (*selection, error) {
	config, err := o.config()
	if err != nil {
		return nil, err
	}
	var result selection
	args := []string{"--target", target}
	if audit {
		args = append(args, "--audit", "true")
	}
	if err := o.bxl(config, "explain.bxl:explain", args, &result); err != nil {
		return nil, err
	}
	r := result.Runtime
	result.Pins, err = tine.ActiveSDK(o.Root, r["profile"], r["triple"], r["linkage"], result.Archives)
	if err != nil {
		return nil, err
	}
	for _, pin := range result.Pins {
		if pin.Role == "sysroot" && pin.ABI != nil && pin.ABI.CPU != r["cpu_isa"] {
			return nil, fmt.Errorf("configured CPU baseline differs from tine.lock, run tine update-rules and tine sync")
		}
	}
	return &result, nil
}

func (o Workspace) Explain(target string, asJSON bool) error {
	result, err := o.selection(target, false)
	if err != nil {
		return err
	}
	r := result.Runtime
	if asJSON {
		encoder := json.NewEncoder(o.Out)
		encoder.SetIndent("", "  ")
		return encoder.Encode(result.runtimeReport)
	}
	fmt.Fprintln(o.Out, result.Target)
	fmt.Fprintf(o.Out, "Compiler  %s  C++%s\n", r["compiler"], r["standard"])
	if r["triple"] != "" {
		fmt.Fprintf(o.Out, "Target    %s  %s  %s\n", r["triple"], r["linkage"], r["profile"])
	}
	why := map[string]string{
		"msan":     "MemorySanitizer requires an instrumented runtime",
		"source":   "selected by runtime[source]",
		"prebuilt": "selected the binary runtime",
		"system":   "using the compiler installation",
	}
	fmt.Fprintf(o.Out, "Runtime   %s (%s)\n", r["strategy"], why[r["strategy"]])
	if result.Seed != "" {
		fmt.Fprintln(o.Out, "Seed     ", result.Seed)
	}
	printAxes := func(label string, axes map[string]string) {
		if len(axes) == 0 {
			return
		}
		var values []string
		for _, key := range slices.Sorted(maps.Keys(axes)) {
			values = append(values, axes[key])
		}
		fmt.Fprintln(o.Out, label, strings.Join(values, " "))
	}
	printAxes("Active   ", result.Constraints)
	printAxes("Retained ", result.Projected)
	printAxes("Removed  ", result.Removed)
	for _, pin := range result.Pins {
		if b := pin.ABI; pin.Role == "sysroot" && b != nil {
			fmt.Fprintf(o.Out, "ABI       %s %s  Linux UAPI %s  %s  %s\n", b.Libc, b.LibcVersion, b.LinuxUAPI, b.CPU, b.Interpreter)
		}
		fmt.Fprintf(o.Out, "%-10s%s  %s\n  archive   %s\n  manifest  %s\n", pin.Role+" ", pin.Selector, pin.Target, pin.Archive, pin.Manifest)
	}
	return nil
}
