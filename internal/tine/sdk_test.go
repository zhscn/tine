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
	data := "[toolchain]\ncompiler='clang@23.1.8-1'\nruntime='libcxx@23.1.8-2'\ntarget='aarch64-unknown-linux-gnu'\nsysroot='el8@2.28.0-1'\n"
	must(t, writeFile(manifestFile, []byte(data)))
	m, err := parseManifest([]byte(data))
	must(t, err)
	pins, err := m.Toolchain.inputs()
	must(t, err)
	type obj = map[string]any
	artifacts := map[string][]obj{}
	for _, pin := range pins {
		name, ver, _ := strings.Cut(pin.Selector, "@")
		version, revision, _ := strings.Cut(ver, "-")
		id := obj{"component": name, "version": version, "release": int(revision[0] - '0')}
		archive := obj{"key": pin.path(), "size": 42, "sha256": digest([]byte(pin.path()))}
		manifest := encoded(obj{
			"schema": "clangup.artifact/v2", "release": id, "runtime_requirements": obj{"triple": pin.Target},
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
	for name, pin := range pins {
		if !strings.Contains(config, fmt.Sprintf("%s_sha256 = %s", name, digest([]byte(pin.path())))) {
			t.Fatal(config)
		}
	}
	must(t, os.WriteFile(manifestFile, []byte(data+"linkage='shared'\n"), 0644))
	wantErr(t, Run("check", Options{}), "stale")
	must(t, Run("sync", Options{Offline: true}))
	if !strings.Contains(read(t, cellFile), "linkage = shared") {
		t.Fatal("missing linkage")
	}
	original := read(t, lockFile)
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
