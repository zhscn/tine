package tine

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSDKLockAndOfflineReplay(t *testing.T) {
	if runtime.GOOS != "linux" || (runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64") {
		t.Skip("Linux SDK")
	}
	workspace(t)
	srv := httptest.NewServer(http.FileServer(http.Dir("sdk")))
	defer srv.Close()
	t.Setenv("TINE_SDK_URL", srv.URL)
	data := "[toolchain]\ncompiler='clang@23.1.8-1'\nruntime='libcxx@23.1.8-2'\ntarget='aarch64-unknown-linux-gnu'\nsysroot='el8@2026.12.1-1'\n"
	must(t, writeFile(manifestFile, []byte(data)))
	m, err := parseManifest([]byte(data))
	must(t, err)
	tc, err := m.Toolchain.normalized()
	must(t, err)
	pins := tc.inputs()
	type obj = map[string]any
	artifacts := map[string][]obj{}
	for key, pin := range pins {
		role, _, _ := strings.Cut(key, ".")
		contract := sdkContract{Role: role}
		switch role {
		case "compiler":
			contract.Driver = "clang"
		case "runtime", "sources":
			contract.Compiler, contract.CompilerVersion = "clang", "23.1.8"
			if role == "sources" {
				contract.Role = "runtime_source"
			} else {
				contract.Sysroot, contract.SysrootVersion = "el8", "2026.12.1"
				contract.Linkages = []string{"static", "shared"}
			}
		}
		name, ver, _ := strings.Cut(pin.Selector, "@")
		version, revision, _ := strings.Cut(ver, "-")
		id := obj{"component": name, "version": version, "release": int(revision[0] - '0')}
		archive := obj{"key": pin.path(), "size": 42, "sha256": digest([]byte(pin.path()))}
		requirements := obj{"triple": pin.Target}
		if role == "sysroot" || role == "runtime" {
			contract.ABI = &TargetABI{Libc: "glibc", LibcVersion: "2.28", LinuxUAPI: "4.18.0-348.el8", CPU: "armv8-a", Interpreter: "/lib/ld-linux-aarch64.so.1"}
			requirements["libc"] = obj{"name": "glibc", "min_version": "2.28"}
			requirements["cpu_isa"] = "armv8-a"
		}
		manifest := encoded(obj{
			"schema": "clangup.artifact/v2", "sdk": contract, "release": id, "runtime_requirements": requirements,
			"artifact": obj{"name": "component.tar.zst", "size": 42, "sha256": archive["sha256"], "compression": "tar.zst", "payload_root": "prefix", "relocatable": true},
		})
		key := filepath.Join(filepath.Dir(pin.path()), "manifest.json")
		must(t, writeFile("sdk/"+key, manifest))
		artifacts[name] = append(artifacts[name], obj{"target": pin.Target, "manifest": obj{"key": key, "size": len(manifest), "sha256": digest(manifest)}, "artifact": archive})
		must(t, writeFile("sdk/"+pin.base()+"/release.json", encoded(obj{"schema": "clangup.release/v2", "release": id, "artifacts": artifacts[name]})))
	}
	descriptor := "sdk/" + pins["compiler"].base() + "/release.json"
	originalRelease := read(t, descriptor)
	must(t, writeFile(descriptor, []byte(strings.Replace(originalRelease, `"size": 42`, `"size": 43`, 1))))
	wantErr(t, Run("lock", Options{}), "inconsistent manifest")
	must(t, writeFile(descriptor, []byte(originalRelease)))
	must(t, Run("lock", Options{}))
	srv.Close()
	must(t, Run("update", Options{Offline: true}))
	must(t, Run("sync", Options{Locked: true, Offline: true}))
	config := read(t, cellFile)
	if !strings.Contains(config, "cpu_isa = armv8-a") {
		t.Fatal(config)
	}
	for name, pin := range pins {
		role, _, _ := strings.Cut(name, ".")
		if !strings.Contains(config, fmt.Sprintf("%s_sha256 = %s", role, digest([]byte(pin.path())))) {
			t.Fatal(config)
		}
	}
	must(t, os.WriteFile(manifestFile, []byte(data+"linkage='shared'\n"), 0644))
	wantErr(t, Run("check", Options{}), "stale")
	must(t, Run("sync", Options{Offline: true}))
	if !strings.Contains(read(t, cellFile), "linkage = shared") {
		t.Fatal("missing linkage")
	}
	var archives []string
	for _, pin := range pins {
		archives = append(archives, digest([]byte(pin.path())))
	}
	active, err := ActiveSDK(".", "single", tc.Targets["single"].Triple, "shared", archives)
	must(t, err)
	_, err = ActiveSDK(".", "single", tc.Targets["single"].Triple, "shared", []string{digest([]byte(pins["compiler"].path()))})
	wantErr(t, err, "sysroot differs")
	if len(active) != len(archives) {
		t.Fatal(active)
	}
	_, err = ActiveSDK(".", "single", tc.Targets["single"].Triple, "static", archives)
	wantErr(t, err, "differs")
	archives[0] = digest([]byte("other"))
	_, err = ActiveSDK(".", "single", tc.Targets["single"].Triple, "shared", archives)
	wantErr(t, err, "differ")
	original := read(t, lockFile)
	must(t, writeFile(lockFile, []byte(strings.Replace(original, "4.18.0-348.el8", "6.12.1", 1))))
	wantErr(t, Run("sync", Options{Locked: true, Offline: true}), "ABI mismatch")
	for _, test := range []struct{ from, to, want string }{
		{`"compiler_version": "23.1.8"`, `"compiler_version": "22.1.8"`, "requires clang"},
		{`"sysroot_version": "2026.12.1"`, `"sysroot_version": "2.29.0"`, "requires sysroot"},
		{`"driver": "clang"`, `"driver": "gcc"`, "Clang driver"},
		{`"role": "runtime_source"`, `"role": "runtime"`, "expected SDK role"},
	} {
		must(t, writeFile(lockFile, []byte(strings.ReplaceAll(original, test.from, test.to))))
		wantErr(t, Run("sync", Options{Locked: true, Offline: true}), test.want)
	}
	must(t, writeFile(lockFile, []byte(strings.Replace(original, digest([]byte(pins["compiler"].path())), "bad", 1))))
	wantErr(t, Run("check", Options{}), "digests")
	must(t, writeFile(lockFile, []byte(original)))
	for _, bad := range []string{strings.Replace(data, "clang@23", "clang@22", 1), strings.Replace(data, "el8", "el7", 1)} {
		must(t, writeFile(manifestFile, []byte(bad)))
		if err := Run("sync", Options{Offline: true}); err == nil {
			t.Fatal("accepted mismatched SDK")
		}
	}
}

func TestRootOverride(t *testing.T) {
	a, b := unit("a", 1), unit("b", 1)
	b.Version = "2"
	a.Products = map[string]product{"a": {Dependencies: deps{"b": {Version: "1"}}}}
	o := overrides{"b": {Version: "2"}}
	l, err := o.resolve(deps{"a": {Version: "1"}}, catalog{"a": {a}, "b": {b}}, nil)
	must(t, err)
	if l.Packages["b"].Version != "2" {
		t.Fatal(l)
	}
}

func TestNamedSDKTargets(t *testing.T) {
	if hostTriple() == "" {
		t.Skip("managed SDKs on Linux")
	}
	const triple = "aarch64-unknown-linux-gnu"
	tc := toolchain{Compiler: "clang@23.1.8-1", Runtime: "stdlib@1.0.0-3", Default: "arm", Linkage: "shared", Targets: map[string]sdkTarget{
		"native": {Triple: hostTriple(), Linkage: "static"},
		"arm":    {Triple: triple, Sysroot: "future_root@4.5.6-7"},
	}}
	normalized, err := tc.normalized()
	must(t, err)
	if normalized.Targets["arm"].Linkage != "shared" || normalized.Targets["native"].Linkage != "static" {
		t.Fatal(normalized)
	}
	pins := normalized.inputs()
	if len(pins) != 5 || pins["compiler"].Target != hostTriple() || pins["sysroot.arm"].Target != triple {
		t.Fatal(pins)
	}
	for k, p := range pins {
		role, _, _ := strings.Cut(k, ".")
		if role == "sources" {
			role = "runtime_source"
		}
		p.SDK = sdkContract{Role: role, Driver: "clang", Compiler: "clang", CompilerVersion: "23.1.8", Linkages: []string{"static", "shared"}, Sysroot: "future_root", SysrootVersion: "4.5.6"}
		p.Manifest, p.Archive = digest([]byte(p.path())), digest([]byte(p.path()))
		pins[k] = p
	}
	sdk := sdkLock{Settings: normalized, Components: pins}
	must(t, sdk.validate())
	p := pins["runtime.arm"]
	p.SDK.Linkages = []string{"static"}
	pins["runtime.arm"] = p
	wantErr(t, sdk.validate(), "shared linkage")
	for _, edit := range []func(*toolchain){
		func(tc *toolchain) { tc.Default = "" },
		func(tc *toolchain) { tc.Sysroot = "another@1.2.3-1" },
		func(tc *toolchain) { tc.Target = "../invalid" },
		func(tc *toolchain) { tc.Runtime = "libcxx@latest" },
		func(tc *toolchain) { tc.Targets = map[string]sdkTarget{"arm": {Triple: "../../unsafe"}} },
		func(tc *toolchain) { tc.Targets = map[string]sdkTarget{"arm": {Triple: "aarch64-unknown-linux-musl"}} },
	} {
		bad := tc
		edit(&bad)
		if _, err := bad.normalized(); err == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
}
