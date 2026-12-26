package tine

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"runtime"
	"strings"
)

// SDK selectors are exact. Buck2 fetches each pinned archive only if an action needs it.
type toolchain struct {
	Compiler string `toml:"compiler" json:"compiler"`
	Target   string `toml:"target" json:"target"`
	Runtime  string `toml:"runtime" json:"runtime"`
	Sysroot  string `toml:"sysroot" json:"sysroot"`
	Linkage  string `toml:"linkage" json:"linkage"`
}

type component struct {
	Selector string `json:"selector"`
	Target   string `json:"target"`
	Manifest string `json:"manifest_sha256"`
	Archive  string `json:"artifact_sha256"`
}

type sdkLock struct {
	Settings   toolchain            `json:"settings"`
	Components map[string]component `json:"components"`
}

var selectorPattern = regexp.MustCompile(`^(clang|libcxx|el7|el8|musl)@([0-9]+\.[0-9]+\.[0-9]+)-[1-9][0-9]*$`)

func (tc toolchain) inputs() (map[string]component, error) {
	arch := map[string]string{"amd64": "x86_64", "arm64": "aarch64"}[runtime.GOARCH]
	if runtime.GOOS != "linux" || arch == "" {
		return nil, fmt.Errorf("managed SDKs require Linux x86_64 or aarch64")
	}
	host := arch + "-unknown-linux-gnu"
	roots := map[string]string{"x86_64-unknown-linux-gnu": "el7", "aarch64-unknown-linux-gnu": "el8", "x86_64-unknown-linux-musl": "musl", "aarch64-unknown-linux-musl": "musl"}
	target := tc.Target
	if target == "" {
		target = host
	}
	if tc.Linkage != "" && tc.Linkage != "shared" && tc.Linkage != "static" {
		return nil, fmt.Errorf("expected static or shared linkage")
	}
	c, r, s := selectorPattern.FindStringSubmatch(tc.Compiler), selectorPattern.FindStringSubmatch(tc.Runtime), selectorPattern.FindStringSubmatch(tc.Sysroot)
	if c == nil || c[1] != "clang" || r == nil || r[1] != "libcxx" || c[2] != r[2] {
		return nil, fmt.Errorf("toolchain requires exact clang and libcxx selectors with matching LLVM versions")
	}
	pins := map[string]component{"compiler": {Selector: tc.Compiler, Target: host}, "runtime": {Selector: tc.Runtime, Target: target}}
	if tc.Sysroot != "" || target != host {
		if s == nil || s[1] != roots[target] {
			return nil, fmt.Errorf("expected a matching sysroot for %s", target)
		}
		pins["sysroot"] = component{Selector: tc.Sysroot, Target: target}
		pins["sources"] = component{Selector: tc.Runtime, Target: "source"}
	}
	return pins, nil
}

func (c component) base() string { return "releases/" + strings.Replace(c.Selector, "@", "/", 1) }
func (c component) path() string { return c.base() + "/targets/" + c.Target + "/component.tar.zst" }

func sdkURL() string {
	if mirror := os.Getenv("TINE_SDK_URL"); mirror != "" {
		return strings.TrimRight(mirror, "/")
	}
	return "https://dl.clangup.dev"
}

func (s store) pinSDK(pins, previous map[string]component) error {
	type object struct {
		Key, SHA256 string
		Size        int64
	}
	type identity struct {
		Component, Version string
		Release            int
	}
	type artifact struct {
		Target             string
		Manifest, Artifact object
	}
	type release struct {
		Schema    string
		Release   identity
		Artifacts []artifact
	}
	s.registry = sdkURL()
	releases := map[string]release{}
	for _, name := range keys(pins) {
		pin := pins[name]
		if prev, exists := previous[name]; exists && prev.Target == pin.Target && prev.Selector == pin.Selector {
			if !sha.MatchString(prev.Archive) || !sha.MatchString(prev.Manifest) {
				return fmt.Errorf("invalid %s digests in tine.lock", name)
			}
			pins[name] = prev
			continue
		}
		rel, ok := releases[pin.Selector]
		if !ok {
			f, err := s.open(pin.base() + "/release.json")
			if err != nil {
				return err
			}
			data, err := readLimited(f, 1<<20)
			f.Close()
			if err != nil {
				return err
			}
			if err = json.Unmarshal(data, &rel); err != nil {
				return err
			}
			id := rel.Release
			if rel.Schema != "clangup.release/v2" || fmt.Sprintf("%s@%s-%d", id.Component, id.Version, id.Release) != pin.Selector {
				return fmt.Errorf("invalid release for %s", pin.Selector)
			}
			releases[pin.Selector] = rel
		}
		for _, a := range rel.Artifacts {
			if a.Target != pin.Target {
				continue
			}
			manifestKey := strings.TrimSuffix(pin.path(), "component.tar.zst") + "manifest.json"
			if pin.Archive != "" || a.Artifact.Key != pin.path() || a.Manifest.Key != manifestKey ||
				a.Artifact.Size <= 0 || a.Manifest.Size <= 0 || a.Manifest.Size > 1<<20 ||
				!sha.MatchString(a.Artifact.SHA256) || !sha.MatchString(a.Manifest.SHA256) {
				return fmt.Errorf("invalid artifact for %s %s", pin.Selector, pin.Target)
			}
			path, err := s.object(a.Manifest.Key, a.Manifest.SHA256)
			if err != nil {
				return err
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			var manifest struct {
				Schema   string
				Release  identity
				Artifact struct {
					Name, SHA256, Compression string
					Size                      int64
					PayloadRoot               string `json:"payload_root"`
					Relocatable               bool
				}
				Requirements struct{ Triple string } `json:"runtime_requirements"`
			}
			if int64(len(data)) != a.Manifest.Size || json.Unmarshal(data, &manifest) != nil ||
				manifest.Schema != "clangup.artifact/v2" || manifest.Release != rel.Release ||
				manifest.Requirements.Triple != pin.Target || manifest.Artifact.Name != "component.tar.zst" ||
				manifest.Artifact.SHA256 != a.Artifact.SHA256 || manifest.Artifact.Size != a.Artifact.Size ||
				manifest.Artifact.Compression != "tar.zst" || manifest.Artifact.PayloadRoot != "prefix" ||
				!manifest.Artifact.Relocatable {
				return fmt.Errorf("inconsistent manifest for %s %s", pin.Selector, pin.Target)
			}
			pin.Archive = a.Artifact.SHA256
			pin.Manifest = a.Manifest.SHA256
		}
		if pin.Archive == "" {
			return fmt.Errorf("missing target %s for %s", pin.Target, pin.Selector)
		}
		pins[name] = pin
	}
	return nil
}

func (s store) sdk(tc *toolchain, old *sdkLock, locked bool) (*sdkLock, error) {
	if tc == nil {
		if locked && old != nil {
			return nil, fmt.Errorf("stale toolchain in tine.lock")
		}
		return nil, nil
	}
	inputs, err := tc.inputs()
	if err != nil {
		return nil, err
	}
	if locked && (old == nil || old.Settings != *tc) {
		return nil, fmt.Errorf("missing or stale toolchain in tine.lock")
	}
	var previous map[string]component
	if old != nil {
		previous = old.Components
		expected, err := old.Settings.inputs()
		if err != nil || len(previous) != len(expected) {
			return nil, fmt.Errorf("invalid SDK in tine.lock")
		}
		for name, want := range expected {
			pin := previous[name]
			if want.Target != pin.Target || want.Selector != pin.Selector {
				return nil, fmt.Errorf("inconsistent SDK pins or host in tine.lock")
			}
		}
	}
	if err := s.pinSDK(inputs, previous); err != nil {
		return nil, err
	}
	return &sdkLock{Settings: *tc, Components: inputs}, nil
}

func (sdk *sdkLock) config(out *strings.Builder) {
	if sdk == nil {
		return
	}
	fmt.Fprintf(out, "\n[tine.sdk]\ntarget = %s\n", sdk.Components["runtime"].Target)
	if sdk.Settings.Linkage != "" {
		fmt.Fprintf(out, "linkage = %s\n", sdk.Settings.Linkage)
	}
	for _, name := range keys(sdk.Components) {
		pin := sdk.Components[name]
		fmt.Fprintf(out, "%s_url = %s/%s\n%s_sha256 = %s\n", name, sdkURL(), pin.path(), name, pin.Archive)
	}
}
