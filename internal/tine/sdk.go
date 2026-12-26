package tine

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
)

type component struct {
	SDK      sdkContract `json:"sdk"`
	Selector string      `json:"selector"`
	Target   string      `json:"target"`
	Manifest string      `json:"manifest_sha256"`
	Archive  string      `json:"artifact_sha256"`
}

type sdkLock struct {
	Settings   toolchain            `json:"settings"`
	Components map[string]component `json:"components"`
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
	byPath := map[string]component{}
	for _, pin := range previous {
		byPath[pin.path()] = pin
	}
	for _, name := range keys(pins) {
		pin := pins[name]
		if prev, exists := byPath[pin.path()]; exists {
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
				SDK      sdkContract `json:"sdk"`
				Schema   string
				Release  identity
				Artifact struct {
					Name, SHA256, Compression string
					Size                      int64
					PayloadRoot               string `json:"payload_root"`
					Relocatable               bool
				}
				Requirements struct {
					Triple string
					CPU    string `json:"cpu_isa"`
					Libc   struct {
						Name    string
						Minimum string `json:"min_version"`
					}
				} `json:"runtime_requirements"`
			}
			if int64(len(data)) != a.Manifest.Size || json.Unmarshal(data, &manifest) != nil ||
				manifest.Schema != "clangup.artifact/v2" || manifest.Release != rel.Release ||
				manifest.Requirements.Triple != pin.Target || manifest.Artifact.Name != "component.tar.zst" ||
				manifest.Artifact.SHA256 != a.Artifact.SHA256 || manifest.Artifact.Size != a.Artifact.Size ||
				manifest.Artifact.Compression != "tar.zst" || manifest.Artifact.PayloadRoot != "prefix" ||
				!manifest.Artifact.Relocatable {
				return fmt.Errorf("inconsistent manifest for %s %s", pin.Selector, pin.Target)
			}
			if b := manifest.SDK.ABI; b != nil {
				req := manifest.Requirements
				if req.Libc.Name != b.Libc || req.Libc.Minimum != b.LibcVersion || req.CPU != b.CPU {
					return fmt.Errorf("inconsistent ABI requirements for %s %s", pin.Selector, pin.Target)
				}
			}
			pin.SDK = manifest.SDK
			pin.Archive = a.Artifact.SHA256
			pin.Manifest = a.Manifest.SHA256
		}
		if pin.Archive == "" {
			return fmt.Errorf("missing target %s for %s", pin.Target, pin.Selector)
		}
		byPath[pin.path()] = pin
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
	settings, err := tc.normalized()
	if err != nil {
		return nil, err
	}
	if locked && (old == nil || !reflect.DeepEqual(old.Settings, settings)) {
		return nil, fmt.Errorf("missing or stale toolchain in tine.lock")
	}
	var previous map[string]component
	if old != nil && (locked || old.Settings.Targets != nil) {
		normalized, err := old.Settings.normalized()
		if err != nil || !reflect.DeepEqual(normalized, old.Settings) {
			return nil, fmt.Errorf("invalid SDK settings in tine.lock")
		}
		if err := old.validate(); err != nil {
			return nil, err
		}
		if locked {
			return old, nil
		}
		previous = old.Components
	}
	sdk := &sdkLock{Settings: settings, Components: settings.inputs()}
	if err := s.pinSDK(sdk.Components, previous); err != nil {
		return nil, err
	}
	return sdk, sdk.validate()
}

func (sdk *sdkLock) config(out *strings.Builder) {
	if sdk == nil {
		return
	}
	write := func(role, key string) {
		if pin, ok := sdk.Components[key]; ok {
			fmt.Fprintf(out, "\n%s_url = %s/%s\n%s_sha256 = %s", role, sdkURL(), pin.path(), role, pin.Archive)
		}
	}
	tc := sdk.Settings
	fmt.Fprintf(out, "\n[tine.sdk]\ndefault = %s\ntargets = %s", tc.Default, strings.Join(keys(tc.Targets), ","))
	write("compiler", "compiler")
	write("sources", "sources")
	for _, name := range keys(tc.Targets) {
		t := tc.Targets[name]
		fmt.Fprintf(out, "\n\n[tine.sdk.%s]\ntriple = %s\nlinkage = %s", name, t.Triple, t.Linkage)
		write("runtime", "runtime."+name)
		write("sysroot", "sysroot."+name)
		if b := sdk.Components["sysroot."+name].SDK.ABI; b != nil {
			fmt.Fprintf(out, "\ncpu_isa = %s", b.CPU)
		}
	}
	out.WriteByte('\n')
}
