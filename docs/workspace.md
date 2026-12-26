# Shared C++ builds with Buck2

Register the compiler and configuration once in the consuming workspace.
An application, a third-party library and the standard library modules
then use the same settings for a given build. For example, switching on
AddressSanitizer changes both the library compilation and the final link.
A library adapter should describe sources, dependencies and library-specific
flags. Leave the runtime, hardening and sanitizer choices to the workspace.

For [Linux runtime builds](buck2/workspace.md#using-clangup-on-linux),
declare compiler, runtime and sysroot releases under `[toolchain]` in
`tine.toml` and run `tine sync`. Use `-m build_runtime` to build the runtime or
`-m msan` for MemorySanitizer. Name [target platforms](buck2/workspace.md#select-a-target-platform)
under `[toolchain.targets]` to select the CPU, runtime and sysroot together.
`tine explain //app:app -m release` shows the active constraints and SDK pins.

## Connect the cells

The [example workspace](../examples/workspace/) uses bundled Prelude and
a local `toolchains` cell. It also needs two source cells. Point `tine` at
this repository's [rules directory](../rules/) and `rules_cppm` at the
`rules/` directory of a compatible rules_cppm checkout.

A project can vendor these directories under `buck/` and declare the
following paths in its existing `.buckconfig` file.

```ini
[cells]
tine = buck/tine
rules_cppm = buck/rules_cppm
toolchains = buck/toolchains

[tine]
compiler = clang
```

Alternatively, publish the two rule directories as [registry packages](registry.md)
and let `tine sync` write the `tine` and `rules_cppm` mappings. Use one mapping
per cell. The example's `local` versions refer to the temporary registry
created by [the cache test](../tests/cache.py). The [Tine starter](buck2/README.md)
already supplies both cells, so it can use the Starlark rules directly in Buck2.

Keep these entry points in the workspace.

| File | Registration |
| --- | --- |
| [PACKAGE](../examples/workspace/PACKAGE) | `cpp_config()` registers Buck2's configuration constructor, aliases and optional workspace defaults. It runs only at the workspace root. |
| [buck/config/BUCK](../examples/workspace/buck/config/BUCK) | `cpp_constraints()` defines the constraint values that toolchains and presets reference under `//buck/config`. |
| [buck/toolchains/BUCK](../examples/workspace/buck/toolchains/BUCK) | `cpp_toolchains()` registers Prelude's `toolchains//:cxx`, the matching `toolchains//:modules` and support tools. |
| [buck/platforms/BUCK](../examples/workspace/buck/platforms/BUCK) | `remote_platform()` provides an optional execution platform for [local cache uploads](../examples/workspace/cache) and [worker execution](../examples/workspace/remote). |

Set `[tine] compiler` to `clang` (default) or `gcc` in the root configuration.
Both the presets and the toolchains read this setting. To use an installed
compiler outside `/usr`, add the appropriate absolute prefix to
`.buckconfig.local`.

```ini
[rules_cppm]
llvm_prefix = /opt/llvm
gcc_prefix = /opt/gcc
```

The workspace can pass `standard = "20"`, `"23"` (default) or `"26"` to
`cpp_toolchains()`. Clang also accepts a `distribution` target that supplies
the compiler as a build input. See the [Clang](../rules/toolchains/clang.bzl)
and [GCC](../rules/toolchains/gcc.bzl) options. To register a custom
`toolchains//:python_bootstrap`, set `register_python = False`.

## Choose a configuration

For a target named `//app:client`, the following commands apply each
configuration to the entire ordinary dependency graph.

```sh
buck2 build //app:client -m debug
buck2 build //app:client -m debug -m asan
buck2 build //app:client -m release
buck2 build //app:client -m release -m no_lto
```

Clang defaults to libc++ with debug hardening. Its release preset uses
fast hardening and ThinLTO. Use `-m debug -m hardening_fast` to change
only the hardening level. GCC uses libstdc++ and enables full LTO for
release. To name a combination, set the root `PACKAGE` to the following.

```python
load("@tine//config:defs.bzl", "cpp_config")

cpp_config(defaults = ["debug"], aliases = {"ci": ["debug", "asan"]})
```

Now `-m ci` selects the sanitizer build. These are workspace conventions.
Buck2 still permits explicit target flags and configuration transitions.
Check adapters for conflicting ABI or runtime flags.

## Reuse dependencies across workspaces

Tine restores packages under stable relative paths. Buck2 can then reuse
an action from a different checkout if the command, declared inputs,
environment, output paths and execution platform produce the same action
digest. NativeLink stores the result in the action cache and the output
data in content-addressed storage. A matching package version alone cannot
identify a compatible BMI.

Keep cell names, package paths and toolchain inputs consistent across
projects. A compiler installed at a fixed path can change in place.
Workers sharing a cache must agree on the compiler, sysroot and system
libraries. Use versioned paths or declared compiler inputs and separate
incompatible worker environments through platform properties or cache
namespaces. The source lockfile identifies package inputs. It does not
track changes to a host compiler.

### Verify with NativeLink

Use a trusted local NativeLink endpoint with an action cache and content-addressed
storage. The default test executes every cache miss locally. The test defaults to plaintext gRPC on
`127.0.0.1:50051`. The execution host must see the configured compiler prefixes,
a compatible standard library with module sources and the Python bootstrap
interpreter. The client needs Buck2, Python 3 and access to the fmt archive
or a populated Tine cache. Run from this repository with absolute paths
for the compiler prefixes.

```sh
go build -o tine .
python3 tests/cache.py --rules-cppm ../rules_cppm --compiler clang --llvm-prefix /opt/llvm
python3 tests/cache.py --rules-cppm ../rules_cppm --compiler gcc --gcc-prefix /usr
```

The test uses the pinned launcher unless you pass `--buck2 /path/to/buck2`. Add
`--mode remote` to exercise a worker with the same toolchain and system
libraries. See [cache setup](buck2/workspace.md#cache-local-builds) for
the per-action upload policy and Clang PCM portability settings.

The test creates two
temporary workspaces with different applications and a shared probe flag
unique to the run. It builds each configuration with `@cache`, moves the first workspace away before the
second build, runs both
binaries and compares the action digests in `buck2 log what-ran`. The
second project must read the `std` and `std.compat` BMIs and the fmt
scan, module compilation and archive from the cache. The test also checks
that configuration changes select distinct compiler actions. An archive
may already be cached when its input object bytes stay identical.
Returning to an unchanged Debug build checks Buck2's local incremental
state separately.

## Verify Linux runtime selection

Run the opt-in integration test with a native glibc SDK. Supply the
installed compiler, sysroot, binary runtime and source package using
absolute paths. The source can be a directory or the release archive.

```sh
export BUCK2="$PWD/starter/common/buck2" TINE_RULES_CPPM="$HOME/code/rules_cppm"
target="$(uname -m)-unknown-linux-gnu"
export LLVM_PREFIX="$(clangup ensure clang@23.1.8-1)"
export TINE_SYSROOT="$(clangup ensure el7 --target "$target")"
export TINE_RUNTIME_PREFIX="$(clangup ensure libcxx@23.1.8-1 --target "$target")"
export TINE_RUNTIME_SOURCES="$(clangup ensure libcxx@23.1.8-1 --target source)"
python3 tests/integration/integration.py Project.test_source_runtime
```

Use `el8` for AArch64. The test puts a second manifest on the search
path, inspects both standard module files, checks MSan diagnostics and
verifies that changing application optimization reuses the runtime.
