package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/zhscn/tine/internal/bucktools"
	"github.com/zhscn/tine/internal/cxxmodules"
)

func buckLabel(arg string) bool {
	cell, target, ok := strings.Cut(arg, "//")
	if !ok || strings.Contains(cell, "/") || cell == "." || cell == ".." {
		return false
	}
	// A repeated separator in an existing relative path is legal on Unix.
	if cell != "" && !strings.Contains(target, ":") && !strings.HasSuffix(target, "...") {
		if _, err := os.Stat(arg); err == nil {
			return false
		}
	}
	return true
}

type buckSelection struct {
	Modifiers []string
	bucktools.CheckOptions
}

func fileExists(path string) bool {
	entry, err := os.Stat(path)
	return err == nil && entry.Mode().IsRegular()
}

func (b buckSelection) workspace(cmd *cobra.Command, labels []string) (*bucktools.Workspace, error) {
	for _, label := range labels {
		if !buckLabel(label) || strings.HasPrefix(label, "-") || strings.ContainsAny(label, "[]\r\n") {
			return nil, fmt.Errorf("expected a Buck2 target label, got %q", label)
		}
	}
	root, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	for !fileExists(filepath.Join(root, ".buckconfig")) {
		parent := filepath.Dir(root)
		if parent == root {
			return nil, fmt.Errorf("no Buck2 workspace (.buckconfig) found")
		}
		root = parent
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	return &bucktools.Workspace{Root: root, Executable: buckExecutable(root), Modifiers: b.Modifiers, Out: cmd.OutOrStdout(), Err: cmd.ErrOrStderr()}, nil
}

func addBuckModifiers(cmd *cobra.Command, opts *buckSelection) {
	cmd.Flags().StringArrayVarP(&opts.Modifiers, "modifier", "m", nil, "Buck2 configuration modifier (repeatable, in order)")
}

func addBuckChecks(cmd *cobra.Command, opts *buckSelection) {
	addBuckModifiers(cmd, opts)
	cmd.Flags().BoolVar(&opts.Deps, "deps", false, "Include configured Buck2 target dependencies")
}

func buckCheck(workspace *bucktools.Workspace, kind string, targets []string, opts bucktools.CheckOptions) error {
	if len(targets) == 0 {
		if opts.Deps {
			return fmt.Errorf("--deps requires an explicit Buck2 label")
		}
		targets = []string{"//..."}
	} else if opts.All {
		return fmt.Errorf("pass Buck2 labels or --all")
	}
	found, err := workspace.Check(kind, targets, opts)
	if err != nil {
		return err
	}
	if found {
		return errFindings
	}
	return nil
}

func checkCommand(name, help string) *cobra.Command {
	var opts buckSelection
	var syntax, dry, check bool
	cmd := &cobra.Command{Use: name + " [label...]", Short: help, RunE: func(cmd *cobra.Command, args []string) error {
		kind := name
		if name == "check" {
			kind = "all"
		}
		if syntax {
			if opts.All || opts.JSON {
				return fmt.Errorf("--syntax cannot be combined with --all or --json")
			}
			kind = "syntax"
		}
		if name == "fmt" && len(args) == 0 && !cmd.Flags().Changed("fix") {
			opts.Fix = !dry && !check && !opts.Diff
		}
		workspace, err := opts.workspace(cmd, args)
		if err != nil {
			return err
		}
		return buckCheck(workspace, kind, args, opts.CheckOptions)
	}}
	addBuckChecks(cmd, &opts)
	flags := cmd.Flags()
	flags.BoolVarP(&opts.All, "all", "a", false, "Rerun checks for the entire workspace")
	flags.BoolVar(&opts.JSON, "json", false, "Emit machine-readable JSON output")
	if name == "check" {
		flags.BoolVar(&syntax, "syntax", false, "Run Clang syntax and semantic checks")
	} else {
		flags.BoolVar(&opts.Fix, "fix", false, "Apply fixes in the workspace")
	}
	if name == "fmt" {
		flags.BoolVar(&opts.Diff, "diff", false, "Show a unified diff")
		flags.BoolVarP(&dry, "dry-run", "d", false, "Check formatting without editing sources")
		flags.BoolVar(&check, "check", false, "Check formatting without editing sources")
		for _, flag := range []string{"dry-run", "check", "diff"} {
			cmd.MarkFlagsMutuallyExclusive("fix", flag)
		}
		cmd.Long = "Format configured workspace sources in place. Explicit Buck2 labels are read-only unless --fix is set."
	}
	return cmd
}

func newPrepareCommand() *cobra.Command {
	var opts buckSelection
	cmd := &cobra.Command{Use: "prepare [//pkg:target] <source>", Short: "Prepare a single compilation database entry and its inputs", Args: cobra.RangeArgs(1, 2), RunE: func(cmd *cobra.Command, args []string) error {
		w, err := opts.workspace(cmd, args[:len(args)-1])
		if err != nil {
			return err
		}
		return buckPrepare(w, args)
	}}
	addBuckModifiers(cmd, &opts)
	return cmd
}

// Preserve the current file on failure and avoid touching unchanged editor inputs.
func publishCompileCommands(dst string, data []byte) error {
	if info, err := os.Lstat(dst); err == nil && info.Mode().IsRegular() && info.Size() == int64(len(data)) {
		if old, err := os.ReadFile(dst); err == nil && bytes.Equal(data, old) {
			return nil
		}
	}
	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".tine-compdb-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Chmod(0644)
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), dst)
}

func newImpactCommand() *cobra.Command {
	var opts buckSelection
	cmd := &cobra.Command{Use: "impact <label>", Short: "Print the configured Buck2 module import graph as JSON", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		o, err := opts.workspace(cmd, args)
		if err != nil {
			return err
		}
		return o.Impact(args[0])
	}}
	addBuckModifiers(cmd, &opts)
	return cmd
}

func newCompDBCommand() *cobra.Command {
	var opts buckSelection
	var output string
	var sourceOnly bool
	cmd := &cobra.Command{
		Use:   "compdb <label...>",
		Short: "Export compile_commands.json for Buck2 targets and their configured dependencies",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			o, err := opts.workspace(cmd, args)
			if err != nil {
				return err
			}
			path := filepath.Join(o.Root, "compile_commands.json")
			if output != "" {
				path, err = filepath.Abs(output)
				if err != nil {
					return err
				}
			}
			db, err := o.Database(args, "", sourceOnly)
			if err != nil {
				return err
			}
			data, err := os.ReadFile(db)
			if err != nil {
				return err
			}
			if err := publishCompileCommands(path, data); err != nil {
				return err
			}
			_, err = fmt.Fprintln(o.Out, path)
			return err
		},
	}
	addBuckModifiers(cmd, &opts)
	cmd.Flags().BoolVar(&sourceOnly, "source-only", false, "Prepare sources and headers, skipping module scans and BMI builds")
	cmd.Flags().StringVarP(&output, "output", "o", "", "Output file (default: compile_commands.json in the Buck2 workspace root)")
	return cmd
}

func buckPrepare(o *bucktools.Workspace, args []string) error {
	var labels []string
	if len(args) > 0 && buckLabel(args[0]) {
		labels = args[:1]
		args = args[1:]
	}
	if len(args) != 1 || buckLabel(args[0]) {
		return fmt.Errorf("expected tine prepare [//pkg:target] <source>")
	}
	path := args[0]
	if len(labels) == 0 {
		abs, err := filepath.Abs(path)
		if err != nil {
			return err
		}
		path, err = filepath.Rel(o.Root, abs)
		if err != nil {
			return err
		}
	}
	path = filepath.Clean(path)
	if !filepath.IsLocal(path) || path == "." {
		return fmt.Errorf("expected a source inside the project or selected package")
	}
	db, err := o.Database(labels, path, false)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(o.Out, db)
	return err
}

func buckExecutable(root string) string {
	if exe := os.Getenv("BUCK2"); exe != "" {
		return exe
	}
	if exe := filepath.Join(root, "buck2"); fileExists(exe) {
		return exe
	}
	return "buck2"
}

func newModulesCommand() *cobra.Command {
	var opts buckSelection
	var options cxxmodules.Options
	var asJSON bool
	cmd := &cobra.Command{Use: "modules", Short: "Inspect C++ modules"}
	check := &cobra.Command{Use: "check [label...]", Short: "Check configured C++ module graphs", RunE: func(cmd *cobra.Command, args []string) error {
		w, err := opts.workspace(cmd, args)
		if err != nil {
			return err
		}
		report, err := w.CheckModules(args, options)
		if err != nil {
			return err
		}
		return writeModuleReport(report, asJSON, w.Out, w.Err)
	}}
	addBuckModifiers(check, &opts)
	flags := check.Flags()
	flags.BoolVar(&options.Advisory, "advisory", false, "Review unused module edges and public visibility")
	flags.BoolVar(&options.StrictNames, "strict-names", false, "Check module names against directory paths")
	flags.StringVar(&options.ModuleName, "module", "", "Root module name for --strict-names")
	flags.BoolVar(&asJSON, "json", false, "Emit machine-readable JSON output")
	cmd.AddCommand(check)
	return cmd
}

func writeModuleReport(report *cxxmodules.Report, asJSON bool, stdout, stderr io.Writer) error {
	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			return err
		}
	} else {
		for _, f := range report.Findings {
			loc := f.File
			if f.Line > 0 {
				loc = fmt.Sprintf("%s:%d", f.File, f.Line)
			}
			if f.Target != "" {
				fmt.Fprintf(stdout, "%s: [%s] (%s) %s\n", loc, f.Code, f.Target, f.Message)
			} else {
				fmt.Fprintf(stdout, "%s: [%s] %s\n", loc, f.Code, f.Message)
			}
		}
		if len(report.Findings) == 0 {
			fmt.Fprintf(stderr, "tine: module check clean (%d module units, %d C++ files)\n", report.ModuleUnits, report.SourceFiles)
		} else {
			fmt.Fprintf(stderr, "tine: %d module layout issue(s) found\n", len(report.Findings))
		}
	}

	if report.HasErrors() {
		return errFindings
	}
	return nil
}

func newExplainCommand() *cobra.Command {
	var opts buckSelection
	cmd := &cobra.Command{Use: "explain <label>", Short: "Show the configured C++ runtime and constraints", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		workspace, err := opts.workspace(cmd, args)
		if err != nil {
			return err
		}
		return workspace.Explain(args[0], opts.JSON)
	}}
	addBuckModifiers(cmd, &opts)
	cmd.Flags().BoolVar(&opts.JSON, "json", false, "Emit machine-readable JSON output")
	return cmd
}

func newAuditCommand() *cobra.Command {
	var opts buckSelection
	var previous, root, sysroot, abiFile string
	var dirs []string
	var deny bool
	cmd := &cobra.Command{Use: "audit <label>", Short: "Build one Linux ELF and check its ABI with clangup", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		workspace, err := opts.workspace(cmd, args)
		if err != nil {
			return err
		}
		var flags []string
		if opts.JSON {
			flags = append(flags, "--format=json")
		}
		if sysroot != "" {
			flags = append(flags, "--sysroot", sysroot)
		}
		if abiFile != "" {
			flags = append(flags, "--abi-file", abiFile)
		}
		if previous != "" {
			flags = append(flags, "--diff", previous)
		}
		if root != "" {
			flags = append(flags, "--rootfs", root)
		}
		for _, d := range dirs {
			flags = append(flags, "--library-dir", d)
		}
		if deny {
			flags = append(flags, "--deny-absolute-rpath")
		}
		ok, err := workspace.Audit(args[0], flags)
		if err != nil {
			return err
		}
		if !ok {
			return errFindings
		}
		return nil
	}}
	addBuckModifiers(cmd, &opts)
	f := cmd.Flags()
	f.BoolVar(&opts.JSON, "json", false, "Emit the clangup.audit/v1 report")
	f.StringVar(&sysroot, "sysroot", "", "Check the ABI from a clangup sysroot selector")
	f.StringVar(&abiFile, "abi-file", "", "Check SDK ABI JSON from a file or - against the configured target")
	cmd.MarkFlagsMutuallyExclusive("sysroot", "abi-file")
	f.StringVar(&previous, "diff", "", "Check for regressions against a previous ELF")
	f.StringVar(&root, "rootfs", "", "Resolve dependencies inside a staged deployment tree")
	f.StringArrayVar(&dirs, "library-dir", nil, "Target-absolute library directory in --rootfs (repeatable)")
	f.BoolVar(&deny, "deny-absolute-rpath", false, "Reject absolute RPATH and RUNPATH entries")
	return cmd
}
