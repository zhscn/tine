package bucktools

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
)

type runtimeReport struct {
	Target      string            `json:"target"`
	Runtime     map[string]string `json:"runtime"`
	Settings    map[string]string `json:"settings"`
	Constraints map[string]string `json:"constraints"`
	Projected   map[string]string `json:"projected,omitempty"`
	Removed     map[string]string `json:"removed,omitempty"`
	Seed        string            `json:"seed,omitempty"`
}

type selection struct {
	runtimeReport
	Artifact string `json:"artifact"`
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
		fmt.Fprintf(o.Out, "Target    %s\n", strings.TrimSpace(strings.Join([]string{r["triple"], r["linkage"], r["profile"]}, " ")))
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
	var settings []string
	for _, k := range slices.Sorted(maps.Keys(result.Settings)) {
		value := result.Settings[k]
		if k == "unwindlib" && value == "auto" {
			value += "(" + r["unwindlib"] + ")"
		}
		settings = append(settings, k+"="+value)
	}
	fmt.Fprintln(o.Out, "Settings ", strings.Join(settings, " "))
	printAxes("Active   ", result.Constraints)
	printAxes("Retained ", result.Projected)
	printAxes("Removed  ", result.Removed)
	return nil
}
