# Workspace setup

A project keeps its own copy of the rules. Put the [starter project](README.md#start-a-project)
outside other Buck2 workspaces so that `./buck2` selects the new root.
If a target appears to be missing, run `./buck2 root --kind project` and
check the reported directory before changing any labels.

| File | Responsibility |
| --- | --- |
| [buck2](../../starter/common/buck2) | DotSlash pin for Buck2 and its bundled Prelude |
| [.buckconfig](../../starter/common/.buckconfig) | Cells, aliases, execution platform and target platform selection |
| [PACKAGE](../../starter/common/PACKAGE) | Default modifiers, project presets and inline test policy |
| [buck/config/](../../starter/common/buck/config/) | Constraint registration and project inline test policy |
| [buck/platforms/](../../starter/common/buck/platforms/) | Execution platforms selected by [@cache](../../starter/common/cache) or [@remote](../../starter/common/remote) |
| [buck/tine/](../../rules/) | Pinned Tine cell with compiler presets, toolchain adapters and execution platform rules |
| `.buckconfig.d/compiler` | Workspace compiler family, [Clang](../../starter/clang/.buckconfig.d/compiler) or [GCC](../../starter/gcc/.buckconfig.d/compiler) |
| [buck/toolchains/BUCK](../../starter/common/buck/toolchains/BUCK) | Workspace registration and project-specific flags |
| [buck/testing/](../../starter/common/buck/testing/) | `mtest_module` and GoogleTest entry point selection |
| [math/BUCK](../../starter/common/math/BUCK) | Example module with inline and integration tests |
| [vendor/mtest/](../../starter/common/vendor/mtest/) | Shared C++20 module, macro header and runner with [Buck2 targets](../../starter/common/vendor/mtest/BUCK) |
| [vendor/gtest/BUCK](../../starter/common/vendor/gtest/BUCK) | Pinned GoogleTest archive and main for integration tests |
| [buck/rules_cppm/](https://github.com/zhscn/rules_cppm/tree/main/rules/) | Named module rules, build tools and the generated `VERSION` file |
| `app/BUCK` | Application and its module dependency |
| `.buckconfig.local` | Local installation paths, ignored by Git |

## Set up local tools

Install [DotSlash](https://dotslash-cli.com/), Python 3.11+ and the system C
library development files. The launcher selects a native binary for Linux
(x86-64 or ARM64) or macOS (Apple silicon). Use one LLVM installation for
`clang++`, `clang-scan-deps`, `llvm-ar`, `llvm-ranlib` and `llvm-nm`.
On Linux, include LLD, compiler-rt and libc++. Include the standard library module sources and manifest for
`import std;`. The [Linux workflow](../../.github/workflows/buck2.yml) lists
the archives, checksums and extraction layout for Clang 23.1.8.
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

In a Clang starter on x86-64 or AArch64 Linux, put exact
[clangup releases](https://github.com/zhscn/clangup/blob/main/docs/toolchains.md)
in `tine.toml`. Keep the starter's `cpp_toolchains()` registration. For example,
this configuration targets x86-64 Linux with the EL7 glibc baseline.

```toml
[toolchain]
compiler = "clang@23.1.8-1"
runtime = "libcxx@23.1.8-2"
target = "x86_64-unknown-linux-gnu"
sysroot = "el7@2026.12.1-1"
linkage = "static"
```

Run `tine sync` and commit the manifest and `tine.lock`. In a fresh checkout,
run `tine sync --locked`. Tine records the release, triple and SHA-256 of
each manifest and archive. The generated `[tine.sdk]` section in
`.buckconfig.d/tine` supplies URLs and digests to Prelude's `http_archive`.
Buck2 fetches archives on demand. `--offline` applies to Tine's metadata
and package preparation. Buck2 needs its own local inputs for an offline
build. Set `TINE_SDK_URL` to a trusted HTTP(S) mirror of the release tree
before sync to use a different origin.

Tine reads the `sdk` contract from each verified clangup manifest. It
checks roles, the driver family, required compiler and sysroot versions,
target triples and supported linkage. The lock keeps those requirements
for offline checks. A package revision can change independently of its
upstream version. A target with a sysroot also pins the runtime source
archive. Treat that archive as executable build code.

The sysroot selector pins a snapshot. For example, `el7@2026.12.1-1`
identifies a package containing glibc 2.17 and the CentOS 7 Linux UAPI
headers. The snapshot number is independent of both versions.
`tine.lock` stores the publisher's `sdk.abi` with each managed Linux sysroot
and runtime. The two contracts must agree. The generated configuration
applies the sysroot's baseline CPU through `-march`. A native toolchain
using host system headers keeps the host policy.

### Select a target platform

A lock selects one Linux host compiler and one or more target configurations.
For a single native target, omit `target` and `sysroot` to use the host
glibc and development headers. For a cross build or a source runtime, supply
the matching sysroot. The short form above defines one target named `single`.

To build for several platforms with the same compiler and runtime release,
replace the top-level `target` and `sysroot` with named tables. Choose a
`default` when there is more than one table. A target inherits the workspace
`linkage`, which defaults to `static`. Target names also serve as modifier
aliases. Use lowercase letters, digits, underscores and hyphens, start with
a letter and avoid `default` and existing aliases.

```toml
[toolchain]
compiler = "clang@23.1.8-1"
runtime = "libcxx@23.1.8-2"
default = "x86_64"

[toolchain.targets.x86_64]
triple = "x86_64-unknown-linux-gnu"
sysroot = "el7@2026.12.1-1"

[toolchain.targets.arm64]
triple = "aarch64-unknown-linux-gnu"
sysroot = "el8@2026.12.1-1"

[toolchain.targets.arm_musl]
triple = "aarch64-unknown-linux-musl"
sysroot = "musl@2026.12.1-1"
linkage = "shared"
```

```sh
tine sync
./buck2 build //app:app -m arm64 -m release
./buck2 build '//app:app?x86_64' '//app:app?arm64'
./buck2 build //app:app --target-platforms root//buck/config:sdk-arm_musl
tine explain //app:app -m arm64 -m release --json
```

Switching targets leaves the lock untouched. Each alias sets the SDK,
Prelude CPU and OS constraints together. For example, `prelude//cpu:arm64`
matches the same target Clang sees as `aarch64`. The execution platform
continues to select the host compiler and build tools. Include a native
GNU profile when the build also compiles C++ generators for the host.

The starter routes `[parser] target_platform_detector_spec` through
`//buck/config:default` and appends `$(config tine.sdk_platforms)` for cells
created by `tine sync`. Keep the execution platform separate. When updating
an existing workspace, refresh `buck/tine` with `tine update-rules`, copy
the [starter's detector settings](../../starter/common/.buckconfig) for
your cells and run `tine sync` to refresh the lock and generated settings.

### Audit a Linux artifact

Install a version of [clangup](https://github.com/zhscn/clangup/blob/main/docs/toolchains.md#audit-linux-artifacts)
with `clangup audit` on PATH. Select a target with one linked ELF default
output. Use the same modifiers for inspection, build and audit.

```sh
tine explain //app:app -m arm64 -m release --json
tine audit //app:app -m arm64 -m release --json
tine audit //app:app -m arm64 -m release --diff ./previous/app
tine audit //app:app -m arm64 -m release --rootfs ./image --library-dir /opt/app/lib
```

`explain` reads the configured graph. Its JSON `inputs` array contains
the ABI for each selected SDK archive that declares one. The sysroot
entry records the C library, Linux UAPI, CPU and interpreter for deployment.

`audit` asks Buck2 to materialize the configured output, then runs the
local inspector. Tine passes the verified lock's sysroot ABI to clangup
over stdin. The inspector does not need an installed SDK or an index
refresh. A managed sysroot lacking ABI metadata requires an updated pin.
With a host or manually configured SDK, the report lists requirements
and checks the target architecture when a triple is available. No libc
version limit applies in that case.

The command returns status 1 for policy violations. `--json` preserves
the `clangup.audit/v1` report on failure. Use `--diff` to reject higher
symbol version requirements and `--deny-absolute-rpath` to reject absolute
search paths. `--rootfs` checks shared library dependencies recursively.
For a package whose search path uses `$ORIGIN`, run `clangup audit` directly
on the executable inside the staged tree. A header version tells you which
kernel interfaces the source can name. Exercise optional system calls and
CPU-specific code on the deployment platform.

### Use a local SDK

For independently provisioned installations, omit `[toolchain]` and
set `[rules_cppm] llvm_prefix` in `.buckconfig.local`. In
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

The [runtime rule](../../rules/toolchains/runtime.bzl) runs locally by default with
Bash, CMake, Ninja and Python. Extracting a compressed archive also
requires tar and zstd. The rule uses the host Clang directly to avoid a
dependency cycle through the application toolchain. Set `runtime_jobs`
to bound parallelism within Ninja. The default is four jobs.

To share runtime builds, give `cpp_toolchains(runtime_environment = "linux-image-v1")`
a stable identifier for the host tools and worker image. All inputs must
be Buck2 artifacts. The identifier is part of the action key. Change it when
the environment changes. It permits cache uploads and worker execution
on the selected platform. Configure the worker image and REAPI endpoint
separately. Use `@cache` for local execution with shared results or
`@remote` for worker execution.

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
load("@tine//toolchains:defs.bzl", "cpp_toolchains")

http_archive(
    name = "llvm",
    urls = ["https://dl.clangup.dev/releases/clang/23.1.8-1/targets/x86_64-unknown-linux-gnu/component.tar.zst"],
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

Copy [rules/](https://github.com/zhscn/rules_cppm/tree/main/rules/) to `buck/rules_cppm/` in the workspace. Register
its cell and the toolchain cell in `.buckconfig`. Keep the bundled
Prelude aliases and include both cells in the platform detector as in
[the starter](../../starter/common/.buckconfig).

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
and GCC templates do this in [common.bzl](../../rules/toolchains/common.bzl).

```python
load("@prelude//tests:test_toolchain.bzl", "noop_test_toolchain")
load("@prelude//toolchains:remote_test_execution.bzl", "remote_test_execution_toolchain")

noop_test_toolchain(name = "test", visibility = ["PUBLIC"])
remote_test_execution_toolchain(name = "remote_test_execution", visibility = ["PUBLIC"])
```

Associate a test with a module using `tests` on `cxx_module`.
To adopt the starter's [module tests](modules.md#module-tests), copy
`buck/testing/`, `vendor/mtest/` and `vendor/gtest/`. Include the `mtest`
and `gtest` cell entries and target platform settings from
[.buckconfig](../../starter/common/.buckconfig).

### Use the starter's build policy

Copy `buck/config/`, `buck/toolchains/`, `buck/tine/`, `.buckconfig.d/compiler`
and the root `PACKAGE` from a project created by `tine new demo`.
Declare `tine = buck/tine` under `[cells]` alongside `rules_cppm` and
`toolchains`. The starter loads Tine's [registration macro](../../rules/toolchains/defs.bzl).
The same `[tine] compiler` setting controls the constraints, aliases and
toolchains. Keep the Tine snapshot intact and edit the call in
`buck/toolchains/BUCK` to customize flags or supply a toolchain archive.

```python
load("@tine//toolchains:defs.bzl", "cpp_toolchains")

cpp_toolchains()
```

This registers `cxx`, `modules`, `genrule`, `python_bootstrap`, `test`,
and `remote_test_execution`. Merge
existing registrations so each label is defined once. If the workspace
already has a configuration constructor, use the [project aliases](../../rules/config/defs.bzl)
in that constructor. Customize [presets and flags](configuration.md)
in the project directories.

When a starter project is [used as a library](dependencies.md#import-a-library),
Buck2 still evaluates its `PACKAGE`. The `cpp_config()` call registers
presets and defaults only at the consuming
workspace root. The library's `@tine` and `@rules_cppm` loads and toolchain
dependencies use the cells selected there. Keep the consumer's rule API
compatible with all library BUCK files.

## Python bootstrap

The module rules, standard library build and tine
checks use Prelude's `toolchains//:python_bootstrap`. The starter
uses `python3` on the execution platform's `PATH`. To select a specific
installation, register it in `buck/toolchains/BUCK` and opt out of the default.

```python
load("@prelude//toolchains:python.bzl", "system_python_bootstrap_toolchain")
load("@tine//toolchains:defs.bzl", "cpp_toolchains")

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

## Update the local rule cell

Commit the launcher, configuration, root `PACKAGE`, rule cell and toolchain
registration with the project. Check `buck/rules_cppm/VERSION` for the
original tag and commit. Run `tine update-rules` to install the Tine CLI's
embedded rules and the latest stable rules_cppm release. Choose a version
with `tine update-rules --rules=v0.7.0`. Both directories must be clean
and tracked by Git. Review the diff before committing. Keep project
presets, tests and the launcher under project control and compare them
to a fresh starter when upgrading the toolchain.
Review the compiler choice in `.buckconfig.d/compiler` and the Tine snapshot in `buck/tine/`
together with the [toolchain registrations](#use-an-existing-clang-toolchain).
Run the project's builds and tests.

When changing the [Buck2 release](https://github.com/meta/buck2/releases),
update the archive size, SHA-256 and URL in the launcher together. Check
compatibility with the bundled Prelude using the
[integration suite](development.md#run-the-test-suite).

## Updating LLVM

For a locked SDK, edit the selectors in `tine.toml` and run `tine sync`.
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
root, add `@remote` to a build, run or test command to share a trusted
REAPI worker pool across worktrees. The flag file selects the project's
limited hybrid executor and sets `--prefer-remote` for that invocation.
Eligible actions, including compilation, archiving and linking, prefer
the worker. Local-only actions such as preparing editor response files
can still run locally. Buck2 does not race both executors in this mode.

```sh
./buck2 build @remote //app:app -m release
./buck2 build @remote '//app:app[compilation-database]'
./buck2 test @remote //math:math
./buck2 log what-ran
```

The test command builds the runner with the selected platform. The
[test process](modules.md#run-tests-on-a-worker) runs locally by default.
Check the `test.run` entry separately from build actions. Run `tine check`,
`tine prepare`, `tine compdb` and `tine impact` as usual. Each command uses its own invocation.

The [remote flag file](../../starter/common/remote) resolves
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
starter, refresh `buck/tine/`, `buck/platforms/BUCK` and the root `cache`
and `remote` flag files together.

When enabling remote execution, supply compatible Python, system headers
and runtimes on every worker. A [directory artifact](#let-buck2-supply-llvm)
makes LLVM available to each action. A local prefix must point to the
same installation on every execution host.

### Cache local builds

With the same endpoint settings, use the [cache flag file](../../starter/common/cache)
to share build results across worktrees and independent projects.

```sh
./buck2 build @cache //app:app -m debug -m asan
./buck2 log what-ran --format json
```

`//buck/platforms:cache` enables remote cache reads and local result
uploads. Execution stays local on a miss. No worker is required. The
C and C++ compiler providers opt into uploads, including module scans,
compilations and standard library BMIs. Per-target overrides still apply.
[Archives and executable links](linking.md#cache-local-archives-and-executable-links)
have separate upload controls. The [fmt module adapter](../../examples/ports/fmt/12.2.1/2/overlay/files/module/BUCK)
enables archive uploads. Generators follow their own rules.

A cached Clang PCM can refer to headers in the producer's working directory.
Both `@cache` and `@remote` enable `-Xclang -fmodules-embed-all-files` so Clang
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
