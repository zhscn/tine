# Buck2 project configuration and cache reuse

A [starter project](buck2/README.md#start-a-project) keeps all build
inputs in its source tree or in Buck2 targets. The DotSlash launcher
selects Buck2 and Prelude. The project maps `rules_cppm` and
`rules_cpp_toolchain` in [.buckconfig](../starter/common/.buckconfig).
The first cell compiles modules. The second supplies configuration and
registers the compiler for both Prelude and module targets.

## Connect the cells

Set the compiler family in `.buckconfig.d/compiler` and edit
`buck/toolchains/BUCK` for project-wide flags. Keep installation paths and
service addresses in `.buckconfig.local`. The [setup guide](buck2/workspace.md)
covers compiler archives, Linux target platforms and remote execution.
To share code, [declare the cell once at the consuming root](buck2/dependencies.md#import-a-library).
The consumer controls the build configuration.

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
load("@rules_cpp_toolchain//config:defs.bzl", "cpp_config")

cpp_config(defaults = ["debug"], aliases = {"ci": ["debug", "asan"]})
```

Now `-m ci` selects the sanitizer build. These are workspace conventions.
Buck2 still permits explicit target flags and configuration transitions.
Check adapters for conflicting ABI or runtime flags.

## Reuse dependencies across workspaces

Buck2 can reuse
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
namespaces.

### Verify with NativeLink

Use a trusted local NativeLink endpoint with an action cache and content-addressed
storage. The default test executes every cache miss locally. The test defaults to plaintext gRPC on
`127.0.0.1:50051`. The execution host must see the configured compiler prefixes,
a compatible standard library with module sources and the Python bootstrap
interpreter. The client needs Buck2, Python 3 and access to the fmt archive
or a populated Buck2 cache. Run from this repository with absolute paths
for the compiler prefixes.

```sh
go build -o tine .
python3 tests/cache.py --compiler clang --llvm-prefix /opt/llvm
python3 tests/cache.py --compiler gcc --gcc-prefix /usr
```

The test uses the pinned launcher unless you pass `--buck2 /path/to/buck2`. Add
`--mode remote` to exercise a worker with the same toolchain and system
libraries. See [cache setup](buck2/workspace.md#cache-local-builds) for
the per-action upload policy and Clang PCM portability settings.

The test creates two
temporary workspaces with different applications and a shared probe flag
unique to the run. It builds each configuration with `@buck/cache`, moves the first workspace away before the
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
export BUCK2="$PWD/starter/common/buck2"
export PATH="$PWD:$PATH"
export LLVM_PREFIX=/opt/sdk/clang
export TINE_SYSROOT=/opt/sdk/sysroot
export TINE_RUNTIME_PREFIX=/opt/sdk/libcxx
export TINE_RUNTIME_SOURCES=/opt/sdk/source.tar.zst
python3 tests/integration/integration.py Project.test_source_runtime
```

The test puts a second manifest on the search
path, inspects both standard module files, checks MSan diagnostics and
verifies that changing application optimization reuses the runtime.
