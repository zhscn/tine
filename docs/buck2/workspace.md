# Workspace setup

Each project checks in its build rules and configuration. Put the [starter project](README.md#start-a-project)
outside other Buck2 workspaces so that `./buck2` selects the new root.
If a target appears to be missing, run `./buck2 root --kind project` and
check the reported directory before changing any labels.

| File | Responsibility |
| --- | --- |
| [buck2](../../starter/common/buck2) | DotSlash pin for Buck2 and its bundled Prelude |
| [.buckconfig](../../starter/common/.buckconfig) | Cells, aliases, execution platform and target platform selection |
| [PACKAGE](../../starter/common/PACKAGE) | Default modifiers and project presets |
| [buck/config/](../../starter/common/buck/config/) | Constraint and platform registration |
| [buck/platforms/](../../starter/common/buck/platforms/) | Execution platforms selected by [@buck/cache](../../starter/common/buck/cache) or [@buck/remote](../../starter/common/buck/remote) |
| `.buckconfig.d/compiler` | Workspace compiler family, [Clang](../../starter/clang/.buckconfig.d/compiler) or [GCC](../../starter/gcc/.buckconfig.d/compiler) |
| [buck/toolchains/BUCK](../../starter/common/buck/toolchains/BUCK) | Workspace registration and project-specific flags |
| [buck/rules_cppm/](../../starter/common/buck/rules_cppm/) | Named module rules and compiler helpers |
| [buck/rules_cpp_toolchain/](../../starter/common/buck/rules_cpp_toolchain/) | Compiler settings, constraints and optional SDK profiles |
| [vendor/](../../starter/common/vendor/) | mtest sources and GoogleTest build adapter |
| [buck/testing.bzl](../../starter/common/buck/testing.bzl) | `project_module` and the root cell's test policy |
| [math/BUCK](../../starter/common/math/BUCK) | Example module with inline and integration tests |
| `app/BUCK` | Application and its module dependency |
| `.buckconfig.local` | Local installation paths, ignored by Git |

## Set up local tools

Install [DotSlash](https://dotslash-cli.com/), Python 3.11+ and the system C
library development files. The launcher selects a native binary for Linux
(x86-64 or ARM64) or macOS (Apple silicon). Use one LLVM installation for
`clang++`, `clang-scan-deps`, `llvm-ar`, `llvm-ranlib` and `llvm-nm`.
On Linux, include LLD, compiler-rt and libc++. Include the standard library module sources and manifest for
`import std;`. The [Linux workflow](../../.github/workflows/buck2.yml) lists
the Fedora packages used for both compiler families.
The [launcher](../../starter/common/buck2) uses the Buck2 release dated 2026-12-15.
Run `./buck2 --version` once online to populate the DotSlash cache.

The sample toolchain uses `/usr/bin/clang++` by default. To use another LLVM
installation, set its absolute prefix in the consuming workspace's ignored
`.buckconfig.local`.

```ini
[rules_cppm]
llvm_prefix = /opt/llvm
```

The starter includes `.clang-format` and `.clang-tidy` at the project root.
Use the matching `clang-format` and `clang-tidy` binaries for
[format and lint checks](tools.md#optional-developer-tools) via `tine`.

### Using LLVM on macOS

Install Xcode or the Command Line Tools and check that `xcrun --show-sdk-path`
returns the active macOS SDK. Set `llvm_prefix` to a complete LLVM installation
with the matching scanner and compiler-rt. The template uses the system linker.
For `import std;`, use a compiler installation configured with matching
libc++ headers, module sources and libraries. The Apple SDK supplies
libc++abi on Darwin.

Before using `import std;` or `import std.compat;`, run
`<llvm_prefix>/bin/clang++ -std=c++23 -stdlib=libc++ -print-library-module-manifest-path`.
If it prints `<NOT PRESENT>`, the driver cannot locate the standard library
module sources through a manifest. Use standard headers in the global module
fragment until a matching manifest and sources are available. The starter's
own named modules work with the SDK headers alone.

### Using clangup on Linux

Choose the compiler for the execution host and a matching runtime for
each target. The Linux runtime supplies libc++, libc++abi, libunwind and
compiler-rt. A sysroot supplies the target C library and headers.
Keep the compiler, runtime and optional runtime sources on the same LLVM
version. The project owns the archive pins and compatibility policy.

For a single SDK, put the following declarations in
`buck/toolchains/BUCK`. This example uses local clangup component archives
under `buck/toolchains/archives/`. To download them instead, replace
each `extract_archive` with a [pinned `http_archive`](#let-buck2-supply-llvm)
of the same name. Buck2 extracts the selected archives on the execution
platform. Configure `runtime_sources` for source builds and MSan.

```python
load("@rules_cpp_toolchain//toolchains:defs.bzl", "cpp_toolchains")

extract_archive(name = "clang", src = "archives/clang.tar.zst")
extract_archive(name = "libcxx", src = "archives/libcxx.tar.zst")
extract_archive(name = "el7", src = "archives/el7.tar.zst")
extract_archive(name = "source", src = "archives/source.tar.zst")

cpp_toolchains(
    standard = "23",
    distribution = ":clang",
    target_triple = "x86_64-unknown-linux-gnu",
    sysroot = ":el7",
    runtime_prefix = ":libcxx",
    runtime_sources = ":source",
)
```

For native Linux builds using host glibc, omit `sysroot` and `target_triple`.
For shared libc++ use `runtime_linkage = "shared"`. Cross builds and source
runtime builds require a sysroot.

### Select a target platform

When one project targets several Linux platforms, declare each runtime
and sysroot archive in `buck/toolchains/BUCK`. For example, add `:el8`
and `:arm_runtime` for an AArch64 glibc build. Replace the single SDK
registration above with the following call.

```python
cpp_toolchains(standard = "23", distribution = ":clang", runtime_sources = ":source")
```

Set `TARGETS` in [config/targets.bzl](../../starter/common/buck/rules_cpp_toolchain/config/targets.bzl).
The first entry is the default. Labels resolve in `toolchains//`. Set
`sysroot = None` for a native profile using host glibc. The optional
`cpu` field adds `-march`. Linkage defaults to `"static"`.

```python
TARGETS = {
    "x86_64": struct(
        triple = "x86_64-unknown-linux-gnu",
        sysroot = ":el7",
        runtime = ":libcxx",
        cpu = "x86-64",
    ),
    "arm64": struct(
        triple = "aarch64-unknown-linux-gnu",
        sysroot = ":el8",
        runtime = ":arm_runtime",
        linkage = "shared",
    ),
}
```

For x86-64 GNU, use `el7` for glibc 2.17 or `el8` for glibc 2.28.
To build both, add a second profile with the same triple and the x86-64
EL8 archive. Reuse libc++ when its manifest lists the matching EL8
snapshot and ABI under `sdk.compatible_sysroots`. Use distinct profile
names so that `-m` selects the intended sysroot.

Each name selects the SDK, Prelude CPU and Linux OS constraints together.
Keep a native GNU entry for C++ generators that execute during the build.
The execution platform selects the host compiler. When adding a cell that
users build directly, add `target:cell_name//...->//buck/config:default`
to `[parser] target_platform_detector_spec` in `.buckconfig`.

```sh
./buck2 build //app:app -m arm64 -m release
./buck2 build '//app:app?x86_64' '//app:app?arm64'
./buck2 build //app:app --target-platforms root//buck/config:sdk-arm64
tine explain //app:app -m arm64 -m release --json
```

### Audit a Linux artifact

`tine audit` builds one configured ELF output and passes its path and
configured target triple, when present, to `clangup audit` on `PATH`.
A plain audit inspects ELF metadata. For a deployment check, provide
the matching sysroot selector or a file containing its `sdk.abi` JSON
object. The file form needs a configured triple and accepts `-` for stdin.

```sh
tine audit //app:app -m release --json
tine audit //app:app -m release --sysroot el7 --deny-absolute-rpath
tine audit //app:app -m arm64 --abi-file sdk/arm64-abi.json
```

Use `--diff previous.elf` to compare deployment requirements. Use
`--rootfs staging` to resolve transitive dependencies in a deployment
tree and repeat `--library-dir /opt/app/lib` for additional target paths.
Exit status 1 reports findings. Exit status 2 indicates a command error.

### Use a local SDK

For independently provisioned installations, set `[rules_cppm] llvm_prefix` in `.buckconfig.local`. In
`buck/toolchains/BUCK`, supply `runtime_prefix` and optionally
`target_triple`, `sysroot`, `runtime_sources` and `runtime_linkage`
to `cpp_toolchains()`. Use versioned absolute paths or Buck2 labels for
the runtime and sysroot directories. A source input can also be a tracked
archive such as `"source.tar.zst"`. Use `distribution` for a compiler
directory supplied by a Buck2 target. When setting a Linux cross triple
manually, supply a Buck2 target platform or CPU modifier matching it,
such as `-m 'prelude//cpu/constraints:cpu[arm64]'` for AArch64. The
toolchain rejects conflicting CPU and OS constraints.

### Build a runtime on demand

The Linux Clang toolchain uses the following choices across Prelude C++,
named modules and standard library imports. The split runtime uses LLD,
compiler-rt and libunwind. The default static linkage embeds the C++
runtime and, on musl, libc. With `linkage = "shared"`, deploy the matching
libraries from `lib/<target>` and set the loader search path. Shared musl
programs need the musl loader. This choice is independent of the Buck2
link style for project libraries.

| Command | Runtime |
| --- | --- |
| `./buck2 run //app:app` | The prebuilt `runtime_prefix` when configured, otherwise the compiler installation and host libraries |
| `./buck2 run //app:app -m build_runtime` | Build the complete base runtime from `runtime_sources` for the selected target and sysroot |
| `./buck2 run //app:app -m msan` | Build libc++ and libc++abi with MemorySanitizer and origin tracking on glibc Linux |

MSan must see writes inside libc++ to distinguish initialized data from
uninitialized memory. Its build reuses compiler-rt and OpenMP from
`runtime_prefix`, or first builds the base runtime when the prefix is
absent. The unwinder stays uninstrumented so MSan can report errors.
Instrument other dependencies that write to application memory as well.
A prebuilt third-party library can still cause false positives.

The runtime rule (`rules_cpp_toolchain//toolchains:runtime.bzl`) runs locally by default with
Bash, CMake, Ninja and Python. Extracting a compressed archive also
requires tar and zstd. The rule uses the host Clang directly to avoid a
dependency cycle through the application toolchain. Set `runtime_jobs`
to bound parallelism within Ninja. The default is four jobs.

To share runtime builds, give `cpp_toolchains(runtime_environment = "linux-image-v1")`
a stable identifier for the host tools and worker image. All inputs must
be Buck2 artifacts. The identifier is part of the action key. Change it when
the environment changes. It permits cache uploads and worker execution
on the selected platform. Configure the worker image and REAPI endpoint
separately. Use `@buck/cache` for local execution with shared results or
`@buck/remote` for worker execution.

Buck2 selects the ordinary or MSan runtime before discarding application
settings such as debug symbols, hardening and LTO from the runtime build.
CPU, OS, SDK selection and project-defined constraints survive this
transition. SDK archive rules unpack each digest on the execution
platform so that application flags do not change those paths. Standard
library BMIs follow the full application configuration. The language
standard comes from `cpp_toolchains(standard = "23")`. The toolchain puts
the selected runtime's `-B` directory first for Clang's module manifest
query and links against that same directory with `-L`. When diagnosing an
unexpected `import std`, inspect `./buck2 log what-ran` for `cpp_std` and
check the PCM inputs with `clang -module-file-info`.

### Let Buck2 supply LLVM

To pin the compiler with the project, declare an installation directory
in `buck/toolchains/BUCK` and pass its label to `cpp_toolchains`. The
following replaces the default Clang registration in a new starter.
The archive contains `bin/`, `lib/` and `include/` at its root. Install
`tar` and `unzstd` on the execution host for this archive format.

```python
load("@rules_cpp_toolchain//toolchains:defs.bzl", "cpp_toolchains")

http_archive(
    name = "llvm",
    urls = ["https://example.org/toolchains/clang-linux-x86_64.tar.zst"],
    sha256 = "<artifact SHA-256 from the selected Clang release>",
    type = "tar.zst",
)

cpp_toolchains(distribution = ":llvm")
```

Any target with one default output directory containing a relocatable LLVM
installation works. For an archive with an enclosing directory, set
`strip_prefix` on `http_archive`. The distribution must run on the execution
platform. Choose either `prefix` or `distribution`. An explicit
distribution ignores `[rules_cppm] llvm_prefix`.

Buck2 fetches the archive on demand and verifies its digest. The driver
reads configuration, headers and libraries beside its executable, so
the entire directory is an input to the actions that use it. This also
means changing an unrelated file in that directory can invalidate those
actions. Update the URL and SHA-256 together and use
`./buck2 log what-ran` after a rebuild to inspect the selected tools.

The example uses the host's system headers, C runtime, GCC support files
and Python. Keep system binutils available for auxiliary tools that
Prelude looks up on `PATH`. Custom scripts that change directories should
make paths from `$(exe ...)` absolute before doing so, preserving the
driver name (for example, `clang++`).

## Add the rules to an existing workspace

Copy [the module rule cell](../../starter/common/buck/rules_cppm/) into
`buck/rules_cppm/`. Merge its mapping into the existing `.buckconfig` and
keep the project's Prelude aliases and toolchain cell.

```ini
[cells]
rules_cppm = buck/rules_cppm
toolchains = buck/toolchains
```

### Use an existing Clang toolchain

Module targets take their compiler, archiver and flags from Prelude's
`toolchains//:cxx`. Set the C++ standard, runtime and compiler arguments
there. Check that the compiler is Clang with makefile header depfiles.
In the same toolchain BUCK file, register the matching LLVM utilities
and depfile processor. Use the same LLVM prefix as the C++ compiler.

```python
load("@rules_cppm//:toolchain.bzl", "module_toolchain")

module_toolchain(name = "modules", prefix = "/opt/llvm", visibility = ["PUBLIC"])
```

If the existing C++ toolchain consumes a directory artifact, pass the
same label as `distribution` in place of `prefix`. The scanner and any [optional developer tools](tools.md#optional-developer-tools)
then use the LLVM installation from that directory.

The depfile processor and standard library modules also require
[`toolchains//:python_bootstrap`](#python-bootstrap). Reuse the existing
registration or add it to the same toolchain cell.
For `cxx_test` and `sh_test`, register the two Prelude
test toolchains if the workspace does not already supply them. The Clang
and GCC templates do this in `rules_cpp_toolchain//toolchains:common.bzl`.

```python
load("@prelude//tests:test_toolchain.bzl", "noop_test_toolchain")
load("@prelude//toolchains:remote_test_execution.bzl", "remote_test_execution_toolchain")

noop_test_toolchain(name = "test", visibility = ["PUBLIC"])
remote_test_execution_toolchain(name = "remote_test_execution", visibility = ["PUBLIC"])
```

To attach existing test targets, use `tests` on `cxx_module`. For the
starter's [module tests](modules.md#module-tests), copy
[`buck/testing.bzl`](../../starter/common/buck/testing.bzl) into the project
and load `project_module` in the module's BUCK file. Copy the relevant
cells under `vendor/` and their `[cells]` entries from the [starter](../../starter/common/.buckconfig).
Inline tests use `mtest` and `//buck/config:compilation_mode[debug]`.
Public API tests use `gtest`.

### Use the starter's build policy

Map `rules_cpp_toolchain = buck/rules_cpp_toolchain` in `[cells]`.
Copy `buck/rules_cpp_toolchain/`, `buck/config/`,
`buck/toolchains/`, `.buckconfig.d/compiler` and the root `PACKAGE` from a
project created by `tine new demo`. The same `[rules_cppm] compiler` setting
controls constraints, aliases and toolchains. Edit the call in
`buck/toolchains/BUCK` to customize flags or supply a toolchain archive.

```python
load("@rules_cpp_toolchain//toolchains:defs.bzl", "cpp_toolchains")

cpp_toolchains()
```

This registers `cxx`, `modules`, `genrule`, `python_bootstrap`, `test`,
and `remote_test_execution`. Merge
existing registrations so each label is defined once. If the workspace
already has a configuration constructor, use the project aliases (`rules_cpp_toolchain//config:defs.bzl`)
in that constructor. Customize [presets and flags](configuration.md)
in the project directories.

When a starter project is [used as a library](dependencies.md#import-a-library),
Buck2 still evaluates its `PACKAGE`. The `cpp_config()` call registers
presets and defaults only at the consuming
workspace root. The library's `@rules_cpp_toolchain` and `@rules_cppm` loads and toolchain
dependencies use the cells selected there. Keep the consumer's rule API
compatible with all library BUCK files. The library's `project_module`
only declares tests in its own workspace.

## Python bootstrap

The module rules, standard library build and tine
checks use Prelude's `toolchains//:python_bootstrap`. The starter
uses `python3` on the execution platform's `PATH`. To select a specific
installation, register it in `buck/toolchains/BUCK` and opt out of the default.

```python
load("@prelude//toolchains:python.bzl", "system_python_bootstrap_toolchain")
load("@rules_cpp_toolchain//toolchains:defs.bzl", "cpp_toolchains")

cpp_toolchains(register_python = False)
system_python_bootstrap_toolchain(
    name = "python_bootstrap",
    interpreter = "/opt/python/bin/python3",
    visibility = ["PUBLIC"],
)
```

For a Buck2-managed interpreter, use Prelude's `python_bootstrap_toolchain`
with an `interpreter` target providing `RunInfo`. Its arguments and artifacts
travel with the command.

## Check a configured toolchain

Build a consumer with the modifiers you want to verify. The starter's
application exercises module scanning, compilation, archiving and linking.

```sh
./buck2 --version
./buck2 build //app:app -m release
./buck2 log what-ran
./buck2 build '//app:app[compilation-database]' -m release --show-output
```

The log shows actions executed by the last build. If Buck2 reused the
outputs, inspect the [compile commands](tools.md#index-a-configured-project)
for the selected compiler, runtime and target flags. For Clang, check
that `clang-scan-deps` comes from the same LLVM installation. For GCC,
check the [module mapper](extensions.md#gcc-backend). To verify standard
module support, build a target that imports `std` or `std.compat`.

## Update the rule cells

Review the differences between the project's `buck/` directory and a fresh
starter. Update the module and toolchain cells together with any changed
registrations. Preserve project settings such as `config/targets.bzl`.
To test a local checkout, map its `rules/` directory under the workspace
in `[cells]`. Build and test the affected configurations before committing.

When changing the [Buck2 release](https://github.com/meta/buck2/releases),
update the archive size, SHA-256 and URL in the launcher together. Check
compatibility with the bundled Prelude using the
[integration suite](development.md#run-the-test-suite).

## Updating LLVM

For a [Buck2-managed installation](#let-buck2-supply-llvm), update the
archive pin in the project. For local installations, use a separate
versioned directory for each release.
Change `[rules_cppm] llvm_prefix` when switching installations. The new
paths appear in the native and module build commands, so Buck2 can
invalidate the corresponding actions.

When a host compiler, symlink target or system header changes in place,
its path can stay the same. Save any [diagnostic logs](tools.md#explain-a-rebuild)
you need and run `./buck2 clean` before rebuilding.

## Execution and target platforms

The sample registers the bundled local execution platform. A generator
referenced by `$(exe :generator)` runs in that configuration. The generated
C++ sources follow the consuming configuration. Use a [named SDK target](#select-a-target-platform) or set `target_triple` and
`sysroot` together in `cpp_toolchains` when selecting a target for the
scanner, compiler and linker. Choose a compiler with the
corresponding backend and a compatible runtime.

Buck2 schedules module scans (`cpp_scan`), translation unit compilation
(`cpp_compile`) and standard library BMI generation (`cpp_std`) on the
selected execution platform. The starter runs these actions locally.
Choosing an LLVM distribution does not enable remote execution.

### Remote execution and shared caching

The starter uses Prelude's local platform by default. From the project
root, add `@buck/remote` to a build, run or test command to share a trusted
REAPI worker pool across worktrees. The flag file selects the project's
limited hybrid executor and sets `--prefer-remote` for that invocation.
Eligible actions, including compilation, archiving and linking, prefer
the worker. Local-only actions such as preparing editor response files
can still run locally. Buck2 does not race both executors in this mode.

```sh
./buck2 build @buck/remote //app:app -m release
./buck2 build @buck/remote '//app:app[compilation-database]'
./buck2 test @buck/remote //math:math
./buck2 log what-ran
```

The test command builds the runner with the selected platform. The
[test process](modules.md#run-tests-on-a-worker) runs locally by default.
Check the `test.run` entry separately from build actions. Run `tine check`,
`tine prepare`, `tine compdb` and `tine impact` as usual. Each command uses its own invocation.

The [remote flag file](../../starter/common/buck/remote) resolves
`//buck/platforms:remote` from the workspace root. The platform detector
also uses `//...`, so renaming the root cell preserves both settings.

`cquery` does not accept `--prefer-remote`. To inspect platform selection,
pass the configuration key directly and use the action log to verify
where commands actually ran.

```sh
./buck2 cquery -c build.execution_platforms=//buck/platforms:remote \
  //app:app -m release --output-attribute buck.execution_platform
```

Set the endpoint once in `~/.buckconfig.d/remote` for all worktrees, or
override it in a checkout's `.buckconfig.local`. For a plaintext service
on the same machine, one address covers execution, action cache and CAS.

```ini
[buck2_re_client]
address = grpc://127.0.0.1:50051
tls = false
```

For network services, use the provider's [TLS and authentication settings](https://buck2.build/docs/users/remote_execution/).
Set `instance_name` if required. Explicit `engine_address`,
`action_cache_address` and `cas_address` override the common address
for their respective services.

Keep platform selection in the flag file. If the scheduler needs worker
properties, provide a JSON object of strings in the same user or checkout
configuration file.

```ini
[remote]
properties = {"OSFamily": "linux"}
```

Both platforms inherit host CPU and OS constraints. To update an existing
starter, review the `rules_cpp_toolchain` pin, `buck/platforms/BUCK` and
the `buck/cache` and `buck/remote` flag files together.

When enabling remote execution, supply compatible Python, system headers
and runtimes on every worker. A [directory artifact](#let-buck2-supply-llvm)
makes LLVM available to each action. A local prefix must point to the
same installation on every execution host.

### Cache local builds

With the same endpoint settings, use the [cache flag file](../../starter/common/buck/cache)
to share build results across worktrees and independent projects.

```sh
./buck2 build @buck/cache //app:app -m debug -m asan
./buck2 log what-ran --format json
```

`//buck/platforms:cache` enables remote cache reads and local result
uploads. Execution stays local on a miss. No worker is required. The
C and C++ compiler providers opt into uploads, including module scans,
compilations and standard library BMIs. Per-target overrides still apply.
[Archives and executable links](linking.md#cache-local-archives-and-executable-links)
have separate upload controls. The fmt module adapter
enables archive uploads. Generators follow their own rules.

A cached Clang PCM can refer to headers in the producer's working directory.
Both `@buck/cache` and `@buck/remote` enable `-Xclang -fmodules-embed-all-files` so Clang
can read these files after the original directory disappears. This increases
PCM size. Custom platforms should arrange equivalent compiler flags.
GCC uses the module mapper with the consuming action's artifact paths.
Keep the compiler, sysroot and runtime consistent and separate incompatible
hosts using execution properties or cache namespaces. See the
[cross-workspace test](../workspace.md#verify-with-nativelink).

To verify reuse, build a target, change a module it imports, rebuild,
then restore the source and build again. In `./buck2 log what-ran --format json`,
look for `Cache` in `reproducer.executor` for the restored actions.
An unchanged build can skip the actions altogether.
