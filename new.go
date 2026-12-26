package main

import (
	"embed"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/spf13/cobra"
	"github.com/zhscn/tine/internal/tine"
)

const (
	rulesRepo           = "https://github.com/zhscn/rules_cppm.git"
	rulesVersionExample = "v0.7.0"
)

var fullShaRe = regexp.MustCompile(`^[0-9a-f]{40}$`)
var rulesTag = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
var preCxxModuleTag = regexp.MustCompile(`^v0\.[0-4]\.`)

func resolveRulesTag(version string) (string, string, error) {
	pattern := "refs/tags/v*"
	if version != "latest" {
		version = "v" + strings.TrimPrefix(version, "v")
		if !rulesTag.MatchString(version) {
			return "", "", fmt.Errorf("expected a rules_cppm version like %s", rulesVersionExample)
		}
		pattern = "refs/tags/" + version
	}
	// Ask Git for numeric version order and include peeled annotated tags.
	out, err := exec.Command("git", "ls-remote", "--tags", "--sort=-v:refname", rulesRepo, pattern, pattern+"^{}").Output()
	if err != nil {
		return "", "", fmt.Errorf("listing rules_cppm tags: %w", err)
	}
	var tag, commit string
	for line := range strings.Lines(string(out)) {
		sha, ref, ok := strings.Cut(strings.TrimSpace(line), "\trefs/tags/")
		name, peeled := strings.CutSuffix(ref, "^{}")
		if !ok || !fullShaRe.MatchString(sha) || !rulesTag.MatchString(name) {
			continue
		}
		if tag == "" || (name == tag && peeled) {
			tag, commit = name, sha
		}
	}
	if tag == "" {
		if version != "latest" {
			return "", "", fmt.Errorf("rules_cppm tag %s not found", version)
		}
		return "", "", fmt.Errorf("no stable rules_cppm tags found")
	}
	if preCxxModuleTag.MatchString(tag) {
		return "", "", fmt.Errorf("rules_cppm %s lacks cxx_module: the Buck2 template requires v0.5.0 or newer", tag)
	}
	return tag, commit, nil
}

//go:embed all:starter rules/*/*.bzl
var starter embed.FS

func newProjectCommand() *cobra.Command {
	var version string
	var gcc bool
	cmd := &cobra.Command{Use: "new <directory>", Short: "Create a Buck2 C++ module workspace", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		return newBuckProject(args[0], version, gcc, cmd.ErrOrStderr())
	}}
	cmd.Flags().StringVar(&version, "rules", "latest", "Stable rules_cppm tag (for example "+rulesVersionExample+")")
	cmd.Flags().BoolVar(&gcc, "gcc", false, "Select the GCC toolchain")
	return cmd
}

func newBuckProject(dir, version string, gcc bool, stderr io.Writer) error {
	if strings.TrimSpace(dir) == "" {
		return fmt.Errorf("expected a project directory")
	}
	dest, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(dest); err == nil {
		return fmt.Errorf("%s already exists", dir)
	} else if !os.IsNotExist(err) {
		return err
	}
	return withRules(version, stderr, func(tmp, tag, commit string) error {
		if err := createProject(dest, tmp, tag+"\n"+commit+"\n", gcc); err != nil {
			return err
		}
		if err := exec.Command("git", "init", "-q", dest).Run(); err != nil {
			fmt.Fprintln(stderr, "tine: warning: git init failed:", err)
		}
		fmt.Fprintf(stderr, "tine: created %s with rules_cppm %s\n  cd %q\n  ./buck2 test //math:math\n  ./buck2 run //app:app -m release\n", dir, tag, dir)
		return nil
	})
}

func withRules(version string, stderr io.Writer, use func(string, string, string) error) error {
	tag, commit, err := resolveRulesTag(version)
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp("", "tine-rules-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	clone := exec.Command("git", "clone", "--quiet", "--depth=1", "--branch", tag, rulesRepo, tmp)
	clone.Stderr = stderr
	if err := clone.Run(); err != nil {
		return fmt.Errorf("fetching rules_cppm %s: %w", tag, err)
	}
	head, err := exec.Command("git", "-C", tmp, "rev-parse", "HEAD").Output()
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(head)) != commit {
		return fmt.Errorf("rules_cppm %s changed during checkout", tag)
	}
	return use(tmp, tag, commit)
}

// Stage beside the destination so an incomplete project never becomes visible.
func createProject(dest, checkout, version string, gcc bool) error {
	parent := filepath.Dir(dest)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(parent, ".tine-new-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	work := filepath.Join(stage, "project")
	preset := "clang"
	if gcc {
		preset = "gcc"
	}
	for _, layer := range []string{"starter/common", "starter/" + preset, "rules"} {
		files, err := fs.Sub(starter, layer)
		if err != nil {
			return err
		}
		path := work
		if layer == "rules" {
			path = filepath.Join(work, "buck/tine")
		}
		if err := os.CopyFS(path, files); err != nil {
			return fmt.Errorf("copying %s: %w", layer, err)
		}
	}
	if err := os.Chmod(filepath.Join(work, "buck2"), 0755); err != nil {
		return err
	}
	source := filepath.Join(checkout, "rules")
	if stat, err := os.Lstat(source); err != nil || !stat.IsDir() {
		return fmt.Errorf("missing rules_cppm rules directory")
	}
	cell := filepath.Join(work, "buck/rules_cppm")
	if err := os.CopyFS(cell, os.DirFS(source)); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(cell, "VERSION"), []byte(version), 0644); err != nil {
		return err
	}
	if err := tine.Init(work); err != nil {
		return err
	}
	return os.Rename(work, dest)
}
