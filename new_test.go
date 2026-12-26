package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zhscn/tine/internal/cxxmodules"
)

func TestStandaloneStarter(t *testing.T) {
	for _, compiler := range []string{"clang", "gcc"} {
		t.Run(compiler, func(t *testing.T) {
			t.Chdir(t.TempDir())
			t.Setenv("TINE_CACHE", filepath.Join(t.TempDir(), "absent"))
			var log bytes.Buffer
			args := []string{"new", "nested/project"}
			if compiler == "gcc" {
				args = append(args, "--gcc")
			}
			if run(args, &log, &log) != 0 {
				t.Fatal(log.String())
			}
			t.Chdir("nested/project")
			read := func(path string) string {
				t.Helper()
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				return string(data)
			}
			if !strings.Contains(read(".buckconfig.d/compiler"), "compiler = "+compiler) {
				t.Fatal("unexpected compiler")
			}
			if st, err := os.Stat("buck2"); err != nil || st.Mode()&0111 == 0 {
				t.Fatal("launcher must be executable")
			}
			cells := read(".buckconfig")
			for name, path := range map[string]string{"rules_cppm": "buck/rules_cppm", "rules_cpp_toolchain": "buck/rules_cpp_toolchain", "mtest": "vendor/mtest", "gtest": "vendor/gtest"} {
				if !strings.Contains(cells, name+" = "+path+"\n") {
					t.Fatal(cells)
				}
			}
			for _, f := range []string{"buck/rules_cppm/defs.bzl", "buck/rules_cppm/stdlib.py", "buck/rules_cpp_toolchain/toolchains/defs.bzl", "vendor/mtest/src/mtest.cppm", "vendor/gtest/BUCK", "buck/testing.bzl"} {
				read(f)
			}
			for _, path := range []string{"tine.toml", "tine.lock", ".tine", ".buckconfig.d/tine", os.Getenv("TINE_CACHE")} {
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Fatalf("unexpected generated state %s", path)
				}
			}
		})
	}
}

func TestNewGuards(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("exists", 0755); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"new", "."}, {"new", "exists"}, {"new", " "}, {"new", "demo", "--unknown"}} {
		var log bytes.Buffer
		if run(args, &log, &log) == 0 {
			t.Fatal(args)
		}
	}
	entries, err := os.ReadDir(".")
	if err != nil || len(entries) != 1 || entries[0].Name() != "exists" {
		t.Fatal(entries, err)
	}
}

func TestBuckModuleSelection(t *testing.T) {
	t.Setenv("TINE_CACHE", t.TempDir())
	t.Setenv("BUCK2", "")
	root := t.TempDir()
	t.Chdir(root)
	write := func(name, data string) {
		t.Helper()
		if err := os.WriteFile(name, []byte(data), 0755); err != nil {
			t.Fatal(err)
		}
	}
	write(".buckconfig", "")
	write("buck2", `#!/bin/sh
set -eu
case "$1" in
 audit) echo '{}' ;;
 uquery) echo root//:demo ;;
 bxl)
   echo "$*" > args
   echo '["manifest with spaces.json"]' ;;
 *) exit 1 ;;
esac
`)
	write("manifest with spaces.json", fmt.Sprintf(`{"version":1,"target":"root//:demo","graph":{"root//:demo":{"module":"demo","sources":{"demo.cppm":%q}}}}`, filepath.Join(root, "demo.cppm")))
	write("demo.cppm", "export module demo;")
	check := func(code int, args ...string) cxxmodules.Report {
		t.Helper()
		var out, stderr bytes.Buffer
		got := run(append([]string{"modules", "check", "--json"}, args...), &out, &stderr)
		if got != code {
			t.Fatalf("%v got %d: %s %s", args, got, out.String(), stderr.String())
		}
		var r cxxmodules.Report
		if got != 2 {
			if err := json.Unmarshal(out.Bytes(), &r); err != nil {
				t.Fatal(err)
			}
		}
		return r
	}
	if err := os.Mkdir("sub", 0755); err != nil {
		t.Fatal(err)
	}
	t.Chdir("sub")
	if r := check(0, "--strict-names"); r.Mode != "buck" || r.ModuleUnits != 1 {
		t.Fatalf("%+v", r)
	}
	t.Chdir(root)
	write("demo.cppm", "export module demo;\nimport missing;")
	if r := check(1, "//:demo", "-m", "debug", "-m", "asan"); len(r.Findings) != 1 || r.Findings[0].Code != "missing-provider" {
		t.Fatalf("%+v", r)
	}
	args, err := os.ReadFile("args")
	if err != nil || !strings.Contains(string(args), "ide.bxl:sources -m debug -m asan -- --target //:demo") {
		t.Fatalf("%s %v", args, err)
	}
	check(2, "//:demo", "-b", "build")
	check(2, "//:demo", "--private-dir", "custom")
	check(2, "//:demo", "sub")
	check(2, "sub", "-m", "release")
	write("buck2", "#!/bin/sh\nexit 1\n")
	check(2, "//:demo")
}

func gitRun(t *testing.T, root string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}
