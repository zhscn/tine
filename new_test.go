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

func TestNewBuckProjectVersions(t *testing.T) {
	repo := initGitRepo(t)
	t.Chdir(t.TempDir())
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url.file://"+repo+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", rulesRepo)
	commit := func(value string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(repo, "rules"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, "rules", "fixture.txt"), []byte(value), 0644); err != nil {
			t.Fatal(err)
		}
		gitRun(t, repo, "add", "rules")
		gitRun(t, repo, "commit", "-qm", value)
	}
	commit("old")
	gitRun(t, repo, "tag", "v2.0.0-rc.1")
	gitRun(t, repo, "tag", "v5.1")
	gitRun(t, repo, "branch", "v9.0.0")
	if _, _, err := resolveRulesTag("latest"); err == nil {
		t.Fatal("selected a non-stable tag")
	}
	gitRun(t, repo, "tag", "v0.4.0")
	for _, version := range []string{"latest", "0.4.0"} {
		if err := newBuckProject("unsupported", version, false, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "v0.5.0") {
			t.Fatalf("expected cxx_module version diagnostic for %s, got %v", version, err)
		}
	}
	gitRun(t, repo, "tag", "v0.5.0")
	commit("new")
	gitRun(t, repo, "tag", "-a", "v0.10.0", "-m", "release")
	if _, _, err := resolveRulesTag("v9.0.0"); err == nil {
		t.Fatal("selected a branch")
	}
	for _, tc := range []struct{ dir, flag, want, tag string }{
		{"latest", "--rules=latest", "new", "v0.10.0"}, {"explicit", "--rules=v0.5.0", "old", "v0.5.0"},
		{"numeric", "--rules=0.10.0", "new", "v0.10.0"}, {"stable", "--rules=latest", "new", "v0.10.0"},
	} {
		args := []string{"new", tc.flag, tc.dir}
		if tc.dir == "explicit" {
			args = append(args, "--gcc")
		}
		var out bytes.Buffer
		if run(args, &out, &out) != 0 {
			t.Fatal(out.String())
		}
		for _, file := range []string{
			"buck2", ".buckconfig", ".gitignore", ".clang-format", ".clang-tidy", "PACKAGE",
			"cache", "tine.toml", "remote", "buck/platforms/BUCK", "buck/tine/platforms/defs.bzl",
			"buck/config/BUCK", "buck/tine/config/backend.bzl", "buck/tine/config/defs.bzl", "buck/tine/config/clang.bzl", "buck/tine/config/gcc.bzl", "buck/config/defs.bzl",
			"buck/testing/defs.bzl", "vendor/mtest/BUCK", "vendor/mtest/include/mtest/mtest.h",
			"vendor/mtest/include/mtest/detail/section.h", "vendor/mtest/include/mtest/detail/process.h",
			"vendor/mtest/src/mtest.cppm", "vendor/mtest/src/runner.cc", "vendor/mtest/src/main.cc",
			"buck/tine/toolchains/defs.bzl", "buck/tine/toolchains/clang.bzl", "buck/tine/toolchains/gcc.bzl", "math/math.cppm", "app/main.cc",
			"math/square.cc", "math/test.cc", "vendor/gtest/BUCK", "buck/tine/toolchains/common.bzl",
		} {
			info, err := os.Stat(filepath.Join(tc.dir, file))
			if err != nil || (file == "buck2" && info.Mode()&0111 == 0) {
				t.Fatalf("invalid starter file %s: %v", file, err)
			}
		}
		if _, err := os.Stat(filepath.Join(tc.dir, "vendor/mtest/CMakeLists.txt")); !os.IsNotExist(err) {
			t.Fatal("Buck2 project should only receive the Buck2 adapter")
		}
		tools, err := os.ReadFile(filepath.Join(tc.dir, "buck/toolchains/BUCK"))
		if err != nil || !strings.Contains(string(tools), "cpp_toolchains()") {
			t.Fatalf("unexpected toolchain for %s: %s", tc.dir, tools)
		}
		preset, err := os.ReadFile(filepath.Join(tc.dir, ".buckconfig.d/compiler"))
		compiler := "clang"
		if tc.dir == "explicit" {
			compiler = "gcc"
		}
		if err != nil || !strings.Contains(string(preset), "compiler = "+compiler) {
			t.Fatalf("unexpected preset for %s: %s", tc.dir, preset)
		}
		if got, err := os.ReadFile(filepath.Join(tc.dir, "buck/rules_cppm/fixture.txt")); err != nil || string(got) != tc.want {
			t.Fatalf("%s: got %q, %v", tc.dir, got, err)
		}
		sha, err := exec.Command("git", "-C", repo, "rev-parse", tc.tag+"^{commit}").Output()
		if err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(filepath.Join(tc.dir, "buck/rules_cppm/VERSION")); err != nil || string(got) != tc.tag+"\n"+string(sha) {
			t.Fatalf("%s: got %q, %v", tc.dir, got, err)
		}
	}
}

func TestNewGuards(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, args := range [][]string{{"new", "."}, {"new", "--rules=main", "demo"}, {"new", "--rules=v1.*", "demo"}, {"new", "--rules=", "demo"}} {
		var log bytes.Buffer
		if run(args, &log, &log) == 0 {
			t.Fatal(args)
		}
		if _, err := os.Stat("demo"); !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
}
func TestBuckModuleSelection(t *testing.T) {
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
func initGitRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	gitRun(t, root, "init", "-q")
	gitRun(t, root, "config", "user.name", "tine test")
	gitRun(t, root, "config", "user.email", "tine@example.invalid")
	return root
}

func gitRun(t *testing.T, root string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

func TestRuleCellUpdate(t *testing.T) {
	repo := initGitRepo(t)
	t.Chdir(repo)
	for _, cell := range []string{"buck/rules_cppm", "buck/tine"} {
		for _, prefix := range []string{"", "stage/new"} {
			dir := filepath.Join(prefix, cell)
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "file"), []byte("cell "+prefix), 0644); err != nil {
				t.Fatal(err)
			}
		}
	}
	gitRun(t, repo, "add", "buck")
	gitRun(t, repo, "commit", "-qm", "vendor")
	if err := os.WriteFile("buck/tine/file", []byte("edited"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := replaceRules("stage/new", "stage"); err == nil {
		t.Fatal("overwrote local changes")
	}
	gitRun(t, repo, "restore", "buck/tine/file")
	if err := replaceRules("stage/new", "stage"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"tine", "rules_cppm"} {
		data, err := os.ReadFile("buck/" + name + "/file")
		if err != nil || string(data) != "cell stage/new" {
			t.Fatal(err, string(data))
		}
	}
}
