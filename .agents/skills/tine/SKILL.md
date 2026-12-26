---
name: tine
description: Create and maintain Buck2 C++ projects with Tine. Use for tine.toml, tine.lock, registry adapters, shared toolchain configuration, NativeLink cache reuse and Tine developer checks.
---

# Tine workflow

Build the CLI with `go build -o tine .`. Use `tine new demo` for Clang,
`--gcc` for GCC, or `--rules=v0.7.0` to pin rules_cppm. Use `tine init` for
an existing workspace. Keep its launcher, compiler, cell paths and project
policy. Build with the project's `./buck2` from the workspace root.

## Dependencies

Check `tine.toml` and `tine.lock` first. Select a trusted registry using
`--registry`, `TINE_REGISTRY` or `[registry].url`. Use `tine sync --locked`
on a fresh checkout, `tine add fmt@12.2.1 --product module` for a new
dependency, `tine remove fmt` to drop a direct dependency, or `tine sync`
after manifest edits. Use root `[overrides]` for an exact version or a
project-relative cell. Use `tine update-rules` for clean Git-tracked
rule cells and review the changes separately from project presets. Keep `.tine/` and
`.buckconfig.d/tine` generated. Reference the adapter's actual target,
such as `fmt//module:fmt`. Check [the registry format](../../../docs/registry.md)
before editing ports. Preserve published revisions.

## Configuration and cache

Use `[tine] compiler` for the workspace, with `[rules_cppm] llvm_prefix`
or `gcc_prefix` in `.buckconfig.local`. Register tools in
`buck/toolchains/BUCK`. Use `-m debug -m asan` or `-m release` consistently
across builds and checks. Keep ABI-affecting defaults in the toolchain.

For [a split Linux Clang runtime](../../../docs/buck2/workspace.md#using-clangup-on-linux),
pin exact compiler and runtime releases in `[toolchain]` in `tine.toml`.
Use a matching target and sysroot for cross-compilation or source builds.
Run `tine sync` and commit the lock. The default linkage is static.
Choose shared linkage when deploying the corresponding DSOs.
For multiple targets, name `[toolchain.targets.<name>]` tables with
`triple`, `sysroot` and optional `linkage`, and set `toolchain.default`.
Use `-m <name>` to select the SDK, CPU and OS together. Route the target
platform detector through `//buck/config:default` as in the starter.
Keep the language standard in `cpp_toolchains()`. Check
`tine explain //app:app -m release -m msan --json` for the selected
runtime, seed, projected constraints and active lock digests.
Read `inputs[].abi` on the sysroot pin for the libc, UAPI, CPU and loader.
Use `tine audit //app:app -m release --json` with the same modifiers to
check the linked Linux ELF against that pin. This step needs `clangup audit`
on PATH. A sysroot version identifies a snapshot independently of glibc.
Set `runtime_environment` in `cpp_toolchains()` only for tracked inputs
and a known host tool environment shared with the worker. Use `-m build_runtime` to build the complete runtime.
On glibc Linux, `-m msan` selects instrumented libc++ automatically.
Check the `cpp_std` action's `-B` search path when debugging imports.

For a trusted REAPI endpoint, use `./buck2 build @cache //app:app` for
local execution and shared results. Use `@remote` to prefer workers.
Check `./buck2 log what-ran --format json` before running another command.
Distinguish a cache hit from a no-op incremental build. Confirm that a
second workspace can import the BMI after the first directory disappears.
See [the cache test](../../../docs/workspace.md#verify-with-nativelink).

## Developer tools

Use `tine modules check //app:app` and `tine impact //app:app` to inspect
module dependencies. Use `tine compdb //app:app` for clangd, add
`--source-only` for clice, or prepare one source with `tine prepare app/main.cc`.
In trusted workspaces use `tine check` for formatting and lint or
`tine check --syntax //app:app --deps` for Clang diagnostics. Bare
`tine fmt` edits files. Use `tine fmt --diff` to preview changes. Explicit
labels are read-only by default. Check [developer tools](../../../docs/buck2/tools.md)
for selection, fixes and incremental behavior.

Run `go test ./...` after code changes. Follow [the integration guide](../../../docs/buck2/development.md)
for compiler, starter, BXL and NativeLink changes.
