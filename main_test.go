package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLI(t *testing.T) {
	examples, err := filepath.Abs("examples/ports")
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	t.Setenv("TINE_REGISTRY", "registry")
	t.Setenv("TINE_CACHE", "cache")
	run := func(args ...string) error {
		t.Helper()
		root := cli()
		root.SetArgs(args)
		return root.Execute()
	}
	for _, args := range [][]string{{"registry", "build", examples, "registry"}, {"init"}, {"sync", "--offline"}, {"lock", "--check"}} {
		if err := run(args...); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	// The example registry references upstream fmt. Only lock should succeed
	// with an empty source cache while offline.
	if err := run("add", "fmt@12.2.1", "--offline"); err == nil || !strings.Contains(err.Error(), "offline") {
		t.Fatalf("add: %v", err)
	}
	if err := run("lock", "--check"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("tine.toml", []byte("[dependencies]\nfmt = '12.2.1'\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := run("sync", "--locked"); err == nil {
		t.Fatal("accepted a stale lock")
	}
	if err := run("lock", "--offline"); err != nil {
		t.Fatal(err)
	}
	if err := run("lock", "--check"); err != nil {
		t.Fatal(err)
	}
}
