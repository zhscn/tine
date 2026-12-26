package tine

import (
	"cmp"
	"fmt"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

// The short form describes a single target. Locks always carry named targets.
type toolchain struct {
	Compiler string               `toml:"compiler" json:"compiler"`
	Runtime  string               `toml:"runtime" json:"runtime"`
	Target   string               `toml:"target" json:"target,omitempty"`
	Sysroot  string               `toml:"sysroot" json:"sysroot,omitempty"`
	Linkage  string               `toml:"linkage" json:"linkage,omitempty"`
	Default  string               `toml:"default" json:"default"`
	Targets  map[string]sdkTarget `toml:"targets" json:"targets"`
}

type sdkTarget struct {
	Triple  string `toml:"triple" json:"triple"`
	Sysroot string `toml:"sysroot" json:"sysroot,omitempty"`
	Linkage string `toml:"linkage" json:"linkage"`
}

// TargetABI records the Linux deployment contract supplied by the SDK publisher.
type TargetABI struct {
	Distribution        string `json:"distribution,omitempty"`
	DistributionVersion string `json:"distribution_version,omitempty"`
	Libc                string `json:"libc"`
	LibcVersion         string `json:"libc_version"`
	LinuxUAPI           string `json:"linux_uapi"`
	CPU                 string `json:"cpu_isa"`
	Interpreter         string `json:"interpreter"`
}

var cpuName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

type sdkContract struct {
	ABI             *TargetABI `json:"abi,omitempty"`
	Driver          string     `json:"driver,omitempty"`
	Role            string     `json:"role"`
	Compiler        string     `json:"compiler,omitempty"`
	CompilerVersion string     `json:"compiler_version,omitempty"`
	Sysroot         string     `json:"sysroot,omitempty"`
	SysrootVersion  string     `json:"sysroot_version,omitempty"`
	Linkages        []string   `json:"linkages,omitempty"`
}

var selectorPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]*@[0-9]+\.[0-9]+\.[0-9]+-[1-9][0-9]*$`)
var linuxTriple = regexp.MustCompile(`^[a-z0-9_]+-[a-z0-9_]+-linux-[a-z0-9_]+$`)

func hostTriple() string {
	arch := map[string]string{"amd64": "x86_64", "arm64": "aarch64"}[runtime.GOARCH]
	if runtime.GOOS != "linux" || arch == "" {
		return ""
	}
	return arch + "-unknown-linux-gnu"
}

func (tc toolchain) normalized() (toolchain, error) {
	host := hostTriple()
	if host == "" {
		return tc, fmt.Errorf("managed SDKs require Linux x86_64 or aarch64")
	}
	if !selectorPattern.MatchString(tc.Compiler) || !selectorPattern.MatchString(tc.Runtime) {
		return tc, fmt.Errorf("toolchain requires exact compiler and runtime selectors")
	}
	if tc.Targets == nil {
		tc.Targets = map[string]sdkTarget{"single": {Triple: cmp.Or(tc.Target, host), Sysroot: tc.Sysroot}}
	} else if tc.Target != "" || tc.Sysroot != "" {
		return tc, fmt.Errorf("use target and sysroot or named toolchain.targets")
	}
	if tc.Default == "" && len(tc.Targets) == 1 {
		tc.Default = keys(tc.Targets)[0]
	}
	if _, ok := tc.Targets[tc.Default]; !ok {
		return tc, fmt.Errorf("toolchain.default must name a target")
	}
	if tc.Linkage != "" && tc.Linkage != "static" && tc.Linkage != "shared" {
		return tc, fmt.Errorf("expected static or shared linkage")
	}
	targets := make(map[string]sdkTarget, len(tc.Targets))
	for _, name := range keys(tc.Targets) {
		t := tc.Targets[name]
		if name == "default" || !cellName.MatchString(name) || !linuxTriple.MatchString(t.Triple) {
			return tc, fmt.Errorf("invalid SDK target %q with triple %q", name, t.Triple)
		}
		t.Linkage = cmp.Or(t.Linkage, tc.Linkage, "static")
		if t.Linkage != "static" && t.Linkage != "shared" {
			return tc, fmt.Errorf("%s: expected static or shared linkage", name)
		}
		if (t.Sysroot != "" || t.Triple != host) && !selectorPattern.MatchString(t.Sysroot) {
			return tc, fmt.Errorf("%s: expected exact sysroot for %s", name, t.Triple)
		}
		targets[name] = t
	}
	return toolchain{Compiler: tc.Compiler, Runtime: tc.Runtime, Default: tc.Default, Targets: targets}, nil
}

func (tc toolchain) inputs() map[string]component {
	pins := map[string]component{"compiler": {Selector: tc.Compiler, Target: hostTriple()}}
	for name, t := range tc.Targets {
		pins["runtime."+name] = component{Selector: tc.Runtime, Target: t.Triple}
		if t.Sysroot != "" {
			pins["sysroot."+name] = component{Selector: t.Sysroot, Target: t.Triple}
			pins["sources"] = component{Selector: tc.Runtime, Target: "source"}
		}
	}
	return pins
}

func matches(selector, name, version string) bool {
	component, release, _ := strings.Cut(selector, "@")
	v, _, _ := strings.Cut(release, "-")
	return component == name && v == version
}

func (sdk sdkLock) validate() error {
	tc := sdk.Settings
	expected := tc.inputs()
	if len(expected) != len(sdk.Components) {
		return fmt.Errorf("invalid SDK in tine.lock")
	}
	seen := map[string]component{}
	for _, name := range keys(expected) {
		want := expected[name]
		pin := sdk.Components[name]
		if pin.Target != want.Target || pin.Selector != want.Selector {
			return fmt.Errorf("inconsistent SDK pins or host in tine.lock")
		}
		if !sha.MatchString(pin.Manifest) || !sha.MatchString(pin.Archive) {
			return fmt.Errorf("invalid %s digests in tine.lock", name)
		}
		if prev, ok := seen[pin.path()]; ok && !reflect.DeepEqual(prev, pin) {
			return fmt.Errorf("conflicting pins for %s", pin.path())
		}
		seen[pin.path()] = pin
		kind, profile, _ := strings.Cut(name, ".")
		role := kind
		if kind == "sources" {
			role = "runtime_source"
		}
		c := pin.SDK
		if c.Role != role {
			return fmt.Errorf("%s %s: expected SDK role %s, got %q", pin.Selector, pin.Target, role, c.Role)
		}
		if a := c.ABI; a != nil {
			if (role != "sysroot" && role != "runtime") || !cpuName.MatchString(a.CPU) || a.Libc == "" || a.LibcVersion == "" || a.LinuxUAPI == "" || !strings.HasPrefix(a.Interpreter, "/") || (a.Distribution == "") != (a.DistributionVersion == "") {
				return fmt.Errorf("invalid ABI metadata for %s", name)
			}
		}
		switch role {
		case "compiler":
			if c.Driver != "clang" {
				return fmt.Errorf("managed SDKs require the Clang driver")
			}
		case "runtime", "runtime_source":
			if !matches(tc.Compiler, c.Compiler, c.CompilerVersion) {
				return fmt.Errorf("%s requires %s@%s, got %s", name, c.Compiler, c.CompilerVersion, tc.Compiler)
			}
			if role == "runtime" {
				t := tc.Targets[profile]
				if !slices.Contains(c.Linkages, t.Linkage) {
					return fmt.Errorf("%s does not support %s linkage", name, t.Linkage)
				}
				if t.Sysroot != "" && !matches(t.Sysroot, c.Sysroot, c.SysrootVersion) {
					return fmt.Errorf("%s requires sysroot %s@%s, got %s", name, c.Sysroot, c.SysrootVersion, t.Sysroot)
				}
				if t.Sysroot != "" && !reflect.DeepEqual(c.ABI, sdk.Components["sysroot."+profile].SDK.ABI) {
					return fmt.Errorf("runtime and sysroot ABI mismatch for %s", profile)
				}
			}
		}
	}
	return nil
}
