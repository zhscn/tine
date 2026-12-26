---
name: tine
description: Create standalone Buck2 C++ projects with Tine. Use for the project starter, Clang and GCC toolchain configuration, SDK selection, NativeLink caching, BXL developer checks, ABI audits and editor setup.
---

# Tine workflow

## Create or inspect a project

Build Tine with `go build -o tine .` and put the binary on `PATH`.
Use `tine new demo` for Clang or `tine new demo --gcc` for GCC. Creation
uses the embedded starter. Keep the launcher, configuration, rule cells
and test adapters in Git. From a checkout, use the project's `./buck2`
directly. Install [DotSlash and the compiler prerequisites](../../../docs/buck2/workspace.md#set-up-local-tools)
before the first build.

Check `./buck2 root --kind project` and inspect `.buckconfig`, `PACKAGE`,
`.buckconfig.d/compiler`, `buck/toolchains/BUCK` and the relevant `BUCK` files.
Run `./buck2 test //math:math` and `./buck2 run //app:app -m release` in a
fresh starter. Replace example labels with the project's own targets.

## Keep build policy in the workspace

- Use the checked-in `buck/rules_cppm` for named modules and Prelude rules
  for ordinary C and C++. The `buck/rules_cpp_toolchain` cell configures both.
  The starter pins rules_cppm v0.8.0. Use `modules = ["net", "net.http"]`
  for primary names sharing a library. Keep partitions with their primary.
  Set `[rules_cppm] compiler` in `.buckconfig.d/compiler`. Keep versioned
  `llvm_prefix` or `gcc_prefix` paths in the ignored `.buckconfig.local`.
- Set defaults and aliases in `PACKAGE`. Set the language standard,
  ABI flags and SDK inputs in `cpp_toolchains()`. For several Linux
  targets, edit [the profile table](../../../docs/buck2/workspace.md#select-a-target-platform).
  Use the same `-m` modifiers in every build and query.
- For a split Linux SDK, pair compatible Clang and libc++ releases.
  Give cross builds a matching sysroot. For GNU x86-64, keep EL7 and EL8
  in separate profiles. Check the runtime manifest for the chosen baseline. For `-m msan` supply glibc
  and runtime sources. Run `tine explain //app:app -m msan --json` to
  check the selected runtime and projected constraints.
- For external code, [declare a local or pinned Git cell](../../../docs/buck2/dependencies.md#import-a-library),
  or keep a BUCK file with `http_archive`, `git_fetch` or `extract_archive`
  and any patch actions under `vendor/`. Map shared dependencies once
  at the consuming root. Make module labels explicit in `deps`.
- Use `project_module` from `buck/testing.bzl` to register [inline tests and
  public API tests](../../../docs/buck2/modules.md#module-tests). Keep the
  test macro with the sources. Run tests in the library checkout and build
  the public label from a consumer to check cross-cell behavior.

## Query a trusted workspace

Use the [developer tools](../../../docs/buck2/tools.md) against the actual build
configuration. Tine supplies a temporary BXL cell and caches its Git bundle
under `TINE_CACHE` or the user cache directory. The project launcher and
build files remain under project control.

- Preview changes with `tine fmt --diff`. Bare `tine fmt` writes files.
  `tine lint` runs clang-tidy. `tine check` combines format and lint checks.
  `tine check --syntax //app:app --deps` requests Clang diagnostics.
- Run `tine modules check //app:app` for source conventions and `tine impact //app:app`
  for the module graph. Inspect `./buck2 build '//math:math[plan]' --show-output`
  to diagnose provider or import problems.
- Use `tine compdb //app:app` to prepare editor inputs, `--source-only` for a
  lightweight database or `tine prepare app/main.cc` for one translation unit.
- Use `tine audit //app:app -m release` with a current `clangup` on `PATH`.
  Supply `--sysroot` or `--abi-file` for a deployment baseline.
- Builds are local by default. Use `@buck/cache` or `@buck/remote` with a
  trusted endpoint and compatible worker environment. Inspect
  `./buck2 log what-ran` after the build to verify actual cache hits.

After changing the starter, rebuild the CLI and follow the
[integration guide](../../../docs/buck2/development.md). Check a fresh Git
checkout with the project launcher as well as the BXL commands.

When maintaining Tine, run `bash tests/check-snapshots.sh` on the committed
tree to check the module rules and shared cmk checker. Edit the toolchain
cell in the starter. For SDK changes, run the [Linux SDK suite](../../../docs/buck2/development.md#test-the-linux-sdk)
with matching component archives and a fresh CLI build.
