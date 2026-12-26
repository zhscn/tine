# Tine

Tine creates Buck2 C++ projects, prepares pinned source dependencies and
runs developer tools against the configured build graph. The generated
workspace builds directly with Buck2. The [workspace rules](docs/workspace.md)
configure Clang or GCC for Prelude, rules_cppm and third-party libraries.

## Start a project

Build Tine with Go 1.26 or newer on Linux or macOS. Install Git, DotSlash, Python 3.11+
and a [matching compiler and standard library](docs/buck2/workspace.md#set-up-local-tools).

```sh
go build -o tine .
export PATH="$PWD:$PATH"
tine new demo                 # or tine new demo --gcc
cd demo
./buck2 run //app:app
./buck2 test //math:math
tine check --syntax           # Clang
tine compdb //app:app
```

`tine new` copies the embedded starter and Tine rules, initializes
`tine.toml` and fetches the latest stable rules_cppm tag via Git. Choose
`--rules=v0.7.0` to pin a release. Existing Buck2 projects can use
`tine init` for dependencies. [Editor tools and checks](docs/buck2/tools.md)
work directly in a trusted Buck2 workspace, even before `tine init`.

On Linux, [pin a complete Clang SDK](docs/buck2/workspace.md#using-clangup-on-linux)
in `tine.toml` and run `tine sync` to let Buck2 fetch each component on demand.
One lock can cover [several target platforms](docs/buck2/workspace.md#select-a-target-platform).
Use `tine explain //app:app -m release` to inspect the selected runtime and inputs.
With `clangup` on PATH, [audit a Linux binary](docs/buck2/workspace.md#audit-a-linux-artifact)
against its locked sysroot with `tine audit //app:app -m release`.

Use [the project guide](docs/buck2/README.md) for targets, tests, linking
and toolchain setup. Builds are local by default. With a trusted REAPI
service configured, [`@cache`](docs/buck2/workspace.md#cache-local-builds)
shares results while executing locally. [`@remote`](docs/buck2/workspace.md#remote-execution-and-shared-caching)
also enables execution on workers.

## Try fmt in a Buck2 project

Applying patches
requires Git. From the Tine checkout, create a local static registry
containing the [fmt adapter](examples/ports/fmt/12.2.1/2).

```sh
go build -o ./tine .
export PATH="$PWD:$PATH"
export TINE_REGISTRY="$PWD/out/registry"
export TINE_EXAMPLES="$PWD/examples"
tine registry build examples/ports "$TINE_REGISTRY"
```

From the root of a Buck2 workspace with Prelude and a C++ toolchain,
run the following commands in the same shell. Use a fresh workspace
with no `hello` directory or existing `fmt` cell. The first sync
downloads fmt from GitHub.

```sh
tine init                     # skip in a project created by tine new
tine add fmt@12.2.1
cp -R "$TINE_EXAMPLES/consumer" hello
./buck2 run //hello:hello
./buck2 test //hello:check
```

The [sample consumer](examples/consumer/BUCK) uses Prelude's
`cxx_binary`. A `cxx_module_binary` can use the same dependency.
To try the module instead, start with an undeclared fmt dependency and run
`tine add fmt@12.2.1 --product module`, depend on `fmt//module:fmt`
and write `import fmt;`. In a workspace that already declares fmt, set
`fmt = { version = "12.2.1", products = ["module"] }` in `tine.toml` and
run `tine sync`. Choose one fmt implementation per executable.
A library that ships its own `BUCK` files can omit the overlay entirely.

Commit `tine.toml`, `tine.lock`, the application targets and the ignore
rules added by `tine init`. Other developers need the same registry
contents. Point `TINE_REGISTRY` at a directory or HTTP endpoint, or
set `[registry].url` in the manifest. From a fresh checkout run
`tine sync --locked` once, then run Buck2 directly.

## Workspace commands

Run Tine at the workspace root. A single `tine.toml` declares the
project's external dependencies.

```toml
[dependencies]
fmt = "12.2.1"
```

| Command | Behavior |
| --- | --- |
| `tine init` | Create a manifest and add generated paths to `.gitignore`. |
| `tine add name@version` | Add an exact dependency and sync. Use repeated `--product` options to replace the default selection. |
| `tine remove name` | Remove a direct dependency and sync. Dependencies still needed by another package remain available. |
| `tine update-rules` | Replace the two clean Git-tracked rule cells. Use `--rules` to pin rules_cppm. |
| `tine lock` | Resolve and write the lockfile. Leaves prepared cells alone. |
| `tine lock --check` | Check that the lock matches the manifest and its dependency graph is complete, using only local metadata. |
| `tine sync` | Prepare the selected cells. Resolve a missing or stale lock, preserving compatible pins. |
| `tine sync --locked` | Restore the recorded inputs and fail if the lock is missing or stale. |
| `tine update` | Pick the highest adapter revision for each requested version and sync. Edit the manifest to change an upstream version. |

`--registry` overrides `TINE_REGISTRY`, which overrides the manifest.
Local paths are relative to the workspace root. `--offline` restricts
Tine to local files and its cache. To reproduce a build in CI, use
`tine sync --locked`. For a disconnected checkout, prepopulate the cache
and use `tine sync --locked --offline`. Buck2 and the toolchain may need
additional inputs of their own.

Tine serializes workspace changes. Run sync between builds so a module scan
and its compilation use the same sources. Treat `.tine/` as generated
data. Tine trusts previously prepared trees with matching keys. To restore
a modified tree move its directory out of `.tine/packages/` and sync again.

See the [registry and lockfile format](docs/registry.md) for adapter
authoring, product selection and publishing. The CLI currently supports
one workspace manifest and one static registry. Build declarations come
from the upstream project or a registry adapter.

The [design study](docs/module-build-queries.md) explores how far Buck2
can take this workflow. The [standalone build system proposal](docs/standalone-build-system.md)
describes how a Rust planner could handle package selection, C++ module
compilation and native linking in a single incremental engine.

Run `go test ./...` to test resolution, registry generation, HTTP replay,
cache recovery and workspace updates. Tests use temporary directories and
a loopback server. See [development](docs/buck2/development.md) for the
compiler, BXL and NativeLink suites.
