package tine

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

// SDKPin identifies one input in the configured toolchain closure.
type SDKPin struct {
	ABI      *TargetABI `json:"abi,omitempty"`
	Role     string     `json:"role"`
	Selector string     `json:"selector"`
	Target   string     `json:"target"`
	Manifest string     `json:"manifest_sha256"`
	Archive  string     `json:"artifact_sha256"`
}

// ActiveSDK joins only archives reached by the configured target to the lock.
// Reading the lock and manifest here must never initiate a resolution or sync.
func ActiveSDK(root, profile, triple, linkage string, archives []string) ([]SDKPin, error) {
	if profile == "" {
		return nil, nil
	}
	data, err := os.ReadFile(filepath.Join(root, lockFile))
	if err != nil {
		return nil, err
	}
	var l lockfile
	if err := decode(data, &l); err != nil {
		return nil, err
	}
	if l.Schema != schema || l.SDK == nil {
		return nil, fmt.Errorf("missing SDK in tine.lock")
	}
	data, err = os.ReadFile(filepath.Join(root, manifestFile))
	if err != nil {
		return nil, err
	}
	manifest, err := parseManifest(data)
	if err != nil {
		return nil, err
	}
	sdk, err := (store{offline: true}).sdk(manifest.Toolchain, l.SDK, true)
	if err != nil {
		return nil, err
	}
	t, ok := sdk.Settings.Targets[profile]
	if !ok || t.Triple != triple || t.Linkage != linkage {
		return nil, fmt.Errorf("SDK profile %s differs from tine.lock, run tine sync", profile)
	}
	if t.Sysroot != "" && !slices.Contains(archives, sdk.Components["sysroot."+profile].Archive) {
		return nil, fmt.Errorf("configured sysroot differs from tine.lock, run tine sync")
	}
	var used []SDKPin
	for _, k := range []string{"compiler", "runtime." + profile, "sysroot." + profile, "sources"} {
		if pin, ok := sdk.Components[k]; ok && slices.Contains(archives, pin.Archive) {
			used = append(used, SDKPin{Role: pin.SDK.Role, Selector: pin.Selector, Target: pin.Target, Manifest: pin.Manifest, Archive: pin.Archive, ABI: pin.SDK.ABI})
		}
	}
	if len(used) != len(archives) || len(used) == 0 {
		return nil, fmt.Errorf("configured SDK archives differ from tine.lock, run tine sync")
	}
	return used, nil
}
