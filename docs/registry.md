# Registry and lockfile format

A Tine registry maps an exact upstream version to one or more adapter
revisions. An adapter supplies Buck2 build files and patches for a
source release. Changing the build files increments the revision and
keeps the original archive reusable.

## Authoring a release

Maintain a directory of ports in Git. `tine registry build PORTS OUTPUT`
finds each `release.json` below PORTS. The JSON fields identify the
release. The directory structure below is a convention.

```text
ports/
└── fmt/12.2.1/1/
    ├── release.json
    └── overlay/
        ├── patches/
        │   ├── 01-headers.patch
        │   └── 02-build.patch
        └── files/
            └── BUCK
```

The [fmt port](../examples/ports/fmt/12.2.1/1/release.json) uses this definition.

```json
{
  "name": "fmt",
  "version": "12.2.1",
  "revision": 1,
  "source": {
    "url": "https://codeload.github.com/fmtlib/fmt/tar.gz/refs/tags/12.2.1",
    "sha256": "449374d74f31b67796dece454d59b93e6f1538efcce0e9ac78000c98142c139e",
    "strip_prefix": "fmt-12.2.1"
  }
}
```

Package names start with a lowercase letter and contain lowercase letters,
digits, underscores or hyphens. Each name must be available as a cell.
Tine reserves `root`, `prelude`, `toolchains` and `tine_store`.
Revisions start at 1. SHA-256 values use lowercase hex and cover the
exact bytes served to the client.

Use an upstream HTTPS URL or a path relative to the registry root.
Tine supports plain, gzip and Zstandard tar archives containing directories
and regular files. Extraction rejects links, special files, path traversal
and Git metadata. Set `strip_prefix` to select a directory inside the
archive. The accepted tree has at most 500,000 files and 8 GiB of file
contents.

The overlay is optional. Tine applies `patches/*.patch` in lexical order
using `git apply --no-index -p1` from the stripped root. It then copies
`files/` over that root. The builder preserves the executable bit on helper scripts and
generates the overlay digest.
Set `cell_path` to expose just one subdirectory of the resulting tree.
For example, a rules repository can expose `rules/` to consumers that
load `@rules_cppm//:defs.bzl`.

## Products

A release with no `products` field supplies a single product named after
the package. For a package with several products, add fields like these
to its release definition.

```json
{
  "default": "json",
  "products": {
    "json": {},
    "yaml": {
      "dependencies": {
        "yaml_cpp": { "version": "0.8.0" }
      }
    }
  }
}
```

An application can request both products in `tine.toml`.

```toml
[dependencies]
formats = { version = "1.0.0", products = ["json", "yaml"] }
```

Each explicit list replaces the default for that request. Tine follows
only selected edges, unions requests from different consumers and
requires all paths to agree on one version per package. Dependencies in
the registry use the object form with `version` and optional `products`.

The adapter owns the target names and the actual Buck2 `deps`. A product
conventionally maps to `package//:product`. Tine makes packages available
to the workspace and leaves direct dependencies and visibility to Buck2.
When an optional product needs a cell, guard its declaration during loading.
For example, call the following macro from the formats adapter's `BUCK`.

```python
def formats():
    selected = read_root_config("tine.products", "formats", "").split(",")
    if "json" in selected:
        cxx_library(name = "json", srcs = ["json.cc"], visibility = ["PUBLIC"])
    if "yaml" in selected:
        cxx_library(
            name = "yaml",
            srcs = ["yaml.cc"],
            deps = ["yaml_cpp//:yaml_cpp"],
            visibility = ["PUBLIC"],
        )
```

Buck2 resolves cell aliases in every `select()` branch while loading a
package. The macro skips the whole declaration when the YAML dependency
is absent. Keep `[tine.products]` under Tine's control.

## Workspace overrides

The workspace can select one version for every consumer of a package.
For a local checkout, provide a project-relative path to a ready-to-use
Buck2 cell. Either field can be used on its own.

```toml
[overrides]
fmt = { version = "12.2.1", path = "vendor/fmt" }
```

Tine resolves product and dependency metadata from the registry at the
selected version. A path replaces the prepared source and overlay, so the
local tree must already supply the expected targets. The lock records the
path. Git or the developer controls its contents. Check all consumers when
overriding a version. Remove overrides that no longer refer to a dependency.

## Publishing

The local registry builder writes three kinds of files.

```text
latest.json
snapshots/<sha256>.json.zst
overlays/<sha256>.tar.zst
```

The pointer contains `schema = 1` and `snapshot = "sha256:<digest>"`.
The snapshot contains `schema` and a sorted `releases` array. Each release
includes its generated `overlay` digest when present. The builder checks
an existing output's latest snapshot to reject removal or mutation of
published revisions. Keep the previous output available to this check.

Publish the immutable objects first, make sure the source archives are
available, then replace `latest.json` last. Serve the compressed objects
as files with no transparent HTTP content decoding. Retain older objects
while locks reference them. The registry builder packages metadata and
overlays only. Clients download upstream archives directly. For long-term
availability, retain copies of sources at risk of disappearing.

Trust the registry as you would the source of build rules. Digests verify
the selected bytes. The registry and its publication channel establish
which digests to trust.

## Locked workspaces

`tine.lock` is JSON with schema 1. `manifest_sha256` covers normalized
dependency requests. Comments and the registry endpoint do not affect
the digest. Tine separately checks the recorded `overrides` and
[toolchain pins](buck2/workspace.md#using-clangup-on-linux). `packages` maps each package name to its release definition
and sorted `selected` products. This includes the source URL and digest,
adapter digest, extraction options and declared product dependencies.
Tine replays these edges and checks the selection before using a matching
lock. `tine lock --check` checks graph consistency, leaving archive and
build verification to sync and Buck2.

A locked replay skips the index. Tine downloads missing archives by the
recorded source URL and overlay digest, verifies them and caches them
under `TINE_CACHE` or the OS user cache directory's `tine` subdirectory.
A new resolution reads the current pointer once. Offline resolution uses
the cached HTTP pointer for that endpoint or a local registry.

Each tree has a key derived from the source digest, strip prefix, overlay
digest, cell path and extraction policy. Tine stages changed trees before
replacing them. `.buckconfig.d/tine` maps `fmt` to the stable directory
`.tine/packages/fmt/src` and exposes product selections per package.
The parent cell `tine_store` keeps inactive trees outside the root
workspace's `//...` pattern. A sync skips unchanged trees and preserves
unchanged config and lockfile timestamps. After writing the cell map it
removes generated trees for packages that left the graph. Keep local edits
in a path override. The package store and the BXL bundle share `TINE_CACHE`.
