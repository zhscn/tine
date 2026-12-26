# Tine

Tine creates standalone C++ projects for Buck2 and runs developer tools
against their configured targets. The project owns its launcher, build
rules, toolchain settings and dependencies. After checkout, use Buck2
directly for builds and tests.

The [embedded rules](starter/common/buck/rules_cppm/) match
[rules_cppm v0.8.0](https://github.com/zhscn/rules_cppm/releases/tag/v0.8.0).
A library can provide [several module names](docs/buck2/modules.md#choosing-a-target).
See the [maintenance guide](docs/buck2/development.md) for snapshot checks and
the Linux SDK suite.

## Start a project

Build the CLI with Go 1.26. For the generated project, install
[DotSlash](https://dotslash-cli.com/), Python 3.11+ and a
[matching compiler and standard library](docs/buck2/workspace.md#set-up-local-tools).

```sh
go build -o tine .
export PATH="$PWD:$PATH"
tine new demo                 # or tine new demo --gcc
cd demo
./buck2 test //math:math
./buck2 run //app:app -m release
```

`tine new` copies the embedded [starter](starter/) and initializes Git
when available. Creation works offline. Commit the generated files,
including the rule cells under `buck/` and the test adapters under `vendor/`.
DotSlash fetches the pinned Buck2 distribution on first use. The inline
unit test uses the included mtest sources. The public API test fetches
GoogleTest through a pinned Prelude archive when first built.

The [Buck2 guide](docs/buck2/README.md) covers modules, tests and project
layout. Choose compiler flags, a [Linux SDK](docs/buck2/workspace.md#using-clangup-on-linux)
and build presets in the project. Keep machine-specific paths in
`.buckconfig.local`. Builds run locally by default. See the
[workspace guide](docs/workspace.md) for shared caching and worker execution.

## Develop against the build graph

Use the same labels and modifiers for Buck2 and the
[developer tools](docs/buck2/tools.md). Tine loads its embedded BXL scripts
for each invocation in a trusted workspace.

| Task | Example |
| --- | --- |
| Preview formatting changes | `tine fmt --diff` |
| Run clang-tidy | `tine lint //app:app` |
| Check formatting and lint | `tine check` |
| Check syntax and semantics with Clang | `tine check --syntax //app:app --deps` |
| Check module declarations | `tine modules check //math:math` |
| Inspect the module graph | `tine impact //app:app` |
| Prepare an editor | `tine compdb //app:app` or `tine prepare app/main.cc` |
| Explain runtime selection | `tine explain //app:app -m release` |
| Inspect a Linux ELF with clangup | `tine audit //app:app -m release` |

## Try fmt in a Buck2 project

From the Tine checkout, copy the [fmt cell](examples/fmt/) and its
[example consumer](examples/consumer/) into the generated project.

```sh
cp -R examples/fmt demo/vendor/fmt
cp -R examples/consumer demo/hello
```

Add `fmt = vendor/fmt` under `[cells]` in `demo/.buckconfig`. From `demo/`,
run `./buck2 run //hello:hello`. Prelude downloads and verifies the upstream
archive. For C++23 module consumers, use `fmt//module:fmt` with `import fmt;`
in place of `fmt//:fmt` and its headers. Choose one implementation per
executable. The [dependency guide](docs/buck2/dependencies.md) also covers
Git cells, patches, system libraries and prebuilt SDKs.

## Contribute

See [template development](docs/buck2/development.md) for the test suites
and rule updates. The [module query model](docs/module-build-queries.md)
and [standalone planner](docs/standalone-build-system.md) explore future designs.
