# Designing a standalone C++ package manager and build system

**Design proposal.** Give package resolution, compilation and linking one
incremental query engine. Put C++ decisions in a native language backend.
Let projects use the same backend through a manifest or through Starlark.
The examples below describe a possible standalone tool. For the shipping
Tine CLI and its Buck2 backend, see the [user guide](../README.md).

Consider a developer asking for a syntax check on a file that imports
`wire`. The answer might need a generated header, a compiler running on
x86-64, an AArch64 sysroot and two binary module interfaces (BMIs). A
subsequent request for an executable also needs an implementation partition
that nobody imports. Enabling MemorySanitizer (MSan) can change which
implementation of the standard library is suitable for either request.

The planner should answer all three requests from the same definitions.
It should be able to read a compiler scan, request a provider it has just
identified and explain why it selected that provider. The main reason to
own the planner is control over **when dependencies become known and how
far a change propagates**. The [companion study](module-build-queries.md)
covers the existing Buck2 implementation, alternatives and experiments.

| Question | Start here |
| --- | --- |
| What would a project need to declare? | [Example workspace](#the-project-a-developer-writes) and [locked inputs](#lock-immutable-inputs) |
| What makes a standard library special? | [Toolchain roles](#treat-libc-as-a-package-with-a-toolchain-role) and [compatibility](#separate-configuration-identity-from-compatibility) |
| Which decisions belong in Rust and Starlark? | [Implementation boundaries](#ownership-of-the-implementation), [compiler queries](#how-a-request-becomes-compiler-work) and [extensions](#extend-the-system-through-typed-declarations) |
| How would we validate the design? | [Incremental execution](#execution-storage-and-incremental-correctness) and [implementation stages](#implementation-sequence-and-decision-criteria) |

## The project a developer writes

Start with a workspace containing an application and a library. The root
selects the toolchain and supplies named configurations. Each member
declares what it needs. The proposed frontend keeps these settings in
the root `tine.toml` alongside the workspace members.

```toml
[workspace]
members = ["app", "wire"]

[toolchain]
compiler = "clang@23.1.8-1"
runtime = "libcxx@23.1.8-2"
target = "x86_64-unknown-linux-gnu"
sysroot = "el7@2026.12.1-1"
linkage = "static"
standard = "c++20"

[profile.msan]
sanitizer = "memory"
```

```toml
# wire/tine.toml
[package]
name = "wire"
version = "0.1.0"
standard = "c++20"

[library]
modules = ["wire"]
```

```toml
# app/tine.toml
[package]
name = "app"
version = "0.1.0"

[dependencies]
wire = { workspace = true }
```

```cpp
// wire/src/wire.cppm
export module wire;
export import :api;
```

```cpp
// wire/src/api.cppm
export module wire:api;
export namespace wire { int decode(int value); }
```

```cpp
// wire/src/decode.cc
module wire:decode;
import :api;
int wire::decode(int value) { return value + 1; }
```

```cpp
// app/src/main.cc
import wire;
int main() { return wire::decode(41) != 42; }
```

The [layout conventions](module-build-queries.md#recommended-project-layouts)
infer the library and executable. The module list advertises a public
name. Omitting the list lets the backend discover names by scanning
candidate units. An explicit `BUILD` file can replace layout inference
for a package with generators, several products or an existing source tree.

| Proposed request | Work the planner must account for |
| --- | --- |
| `tine lock` | Resolve members, product edges and pinned inputs for the selected platforms, including permitted runtime alternatives. |
| `tine check app/src/main.cc` | Find the owning product, prepare the compile environment, scan the importer, supply `wire:api` and `wire` and request diagnostics. |
| `tine build app` | Reuse those interfaces, compile the remaining objects including `decode.cc`, create the library and link the application. |
| `tine run app --profile msan` | Select the instrumented runtime, build matching variants of the program and run it on a compatible platform. |
| `tine explain app --profile msan` | Show the dependency path, selection criteria and recorded reuse or invalidation decisions. |

If a file belongs to several products with different settings, a file
request lists the choices and accepts an explicit product qualifier.
A check must use the same compile inputs as the chosen build. Some
compilers also emit objects while satisfying a prerequisite BMI request.

## Ownership of the implementation

Use Rust for the daemon and the bundled backends. Start with a pinned
revision of DICE, Buck2's incremental computation library. The
[planner prototype](module-build-queries.md#a-directly-queryable-module-planner-on-dice)
shows how a query can discover new dependencies as it runs. Keep key
registration, transactions and invalidation in the host. The language
backend defines the typed questions and the equality of the answers.

| Module | Owns | Returns |
| --- | --- | --- |
| `workspace` | Manifest parsing, registry adapters, resolution, lock replay and immutable source trees | Selected products and pinned input handles |
| `engine` | Requests, transactions, filesystem observations, cancellation and tracing | Typed query results and dependency edges |
| `execution` | Tool execution, input trees, resource limits, caches and materialization | Verified output digests and diagnostics |
| `native` | Target platforms, object variants, archives, link order and deployment | Link plans, native artifacts and runfiles |
| `cpp` | Compiler drivers, runtime composition, scanning, module ownership and BMI production | Compile environments, bindings and unit outputs |
| `extensions` | Starlark loading, declarations, provider validation and adapter versioning | The same product and action descriptions used by built-in rules |
| `cli` | User intent, diagnostics and explicit writes such as lock updates and installation | A command result for the requested snapshot |

The engine knows that a key depends on other keys. The C++ backend knows
why a partition belongs to a particular module. A package adapter knows
which upstream files implement a product. This division lets a new
compiler change the scan protocol while leaving resolution and the native
linker intact.

A useful test for a built-in concept is whether independent consumers
must agree on its meaning. The compiler, linker, binary package selector
and deployment planner must agree on the active C++ runtime. Give that
role a typed contract. Only the libc++ recipe needs to know which CMake
options produce a particular archive. Keep those options with the package.
This keeps the engine independent of both LLVM and the registry schema.

## Resolve once and build on demand

A **package** identifies a release. A **product** is a public selection
such as a library or a generator. A **component** groups sources and owns
their definitions. One library can expose several named modules. A
**configured product** selects a specific target and settings. A
**provider** is a typed description of what that product offers, including
handles to outputs that may still need building.

Keep three kinds of edges in the same engine. Collapsing them into one
generic dependency list loses information.

| Edge | What it establishes | Example |
| --- | --- | --- |
| Declared | A product may obtain a specific capability from another product | `app` can directly import `wire`. |
| Discovered | A configured operation actually reads an input | The scan of `wire.cppm` requires `wire:api`. |
| Delivery | A native product must supply code or runtime files | The archive owns `decode.o` even when there is no import of `:decode`. |

### Lock immutable inputs

Resolve the workspace globally. Begin with exact versions, one version per
package, a root override and explicit product selection. Merge a diamond
only when the selected release, adapter and requirements agree. On conflict,
report both paths and the first incompatible requirement. A root override
still has to satisfy product and ABI constraints.

Normalize source archives, binary SDKs, compiler distributions and runtime
sources into the same release records. A registry adapter translates the
[proposed catalog](module-build-queries.md#candidate-registry-snapshots-and-lockfile) or the
[clangup release layout](https://github.com/zhscn/clangup/blob/main/distribution/README.md)
into these records. It describes archive integrity, extraction, patches,
provided products, supported platforms and the build recipe. Keep release
selection independent of where a mirror serves the bytes.

1. An explicit lock operation reads a consistent registry snapshot and
   records exact release identities, adapter revisions, ordered overlay
   inputs, product edges and artifact digests. Record the execution and
   target selectors needed to choose tools. Pin any permitted source
   fallback and its build inputs at the same time.
2. Validate the graph and atomically replace the lock if the observed
   manifest revision still matches. A build replays one lock snapshot.
   A new target or an unpinned alternative requires an explicit lock update.
3. Fetch each requested object by digest. Verify it, unpack it into a
   private directory and apply the ordered overlay. Publish the prepared
   tree only after success. Track a local checkout through file and
   directory observations. Its lock entry identifies the path, while its
   current contents determine build inputs.
4. During a locked build, a missing or corrupt selected binary is a fetch
   error. An incompatible binary can select the pinned source alternative
   by policy. A network outage must never change which implementation wins.

### Project the facts each query reads

`ResolveWorkspace` returns an immutable graph. Give it a stable workspace
key and track its manifest and lock inputs inside the computation. Project
that graph by package, product and edge. A source fetch observes the
archive pin. A module lookup observes the visible owners for one name.
A configuration check observes the selected schema and requirements on
the active edges. Missing entries are observable results too.

A new server dependency may change the global resolution while leaving
the application's `wire` selection equal. DICE can stop propagation at
that projection. Putting the full lock digest or transaction number in
every compile key would discard this benefit. The
[workspace study](module-build-queries.md#global-resolution-and-per-package-projections)
describes the projection API.

## Treat libc++ as a package with a toolchain role

The resolver can acquire libc++ exactly as it acquires a third-party
library. The C++ backend supplies the implicit dependency to every
configured C++ component. The workspace chooses which package fills that
role. An ordinary C translation unit can use the same target SDK while
omitting C++ headers and the C++ standard library.

Separate the machine running a program from the machine the output targets.
A schema compiler built for x86-64 can generate sources for AArch64.
Its execution environment and any target data it reads enter the generator
key. Its own C++ dependencies use the execution platform's runtime.

```text
RuntimeSelection(target, requirements, locked candidates)
    ├── binary → verified target archive
    └── source → runtime recipe
                    ├── BootstrapCompiler(execution, target)
                    ├── pinned sources and build tools
                    └── required seed artifacts

Compiler(execution) + Sysroot(target) + SelectedRuntime(target)
    └── CppToolchain(execution, target, runtime policy)
            ├── C++ headers and ABI settings
            ├── standard module sources
            └── linker inputs and deployment files
```

Choose the branch from locked metadata before fetching the selected
inputs. A binary consumer can skip runtime sources and bootstrap tools.
The bootstrap compiler combines the execution platform's driver with
the target sysroot and any required seed builtins. The runtime recipe
cannot request the completed C++ toolchain it is constructing. For a
musl bootstrap the recipe may first install libc headers, then build
compiler builtins, then finish libc. Keep these
steps explicit if building the sysroot itself. The first implementation
consumes an already built sysroot.

A package can publish related components together. The current clangup
Linux runtime archive carries libc++, libc++abi, libunwind, compiler-rt
and OpenMP. A single content digest can supply several typed roles.
The planner tracks the selected inputs for each operation and deduplicates
the download.

### Select an implementation

First derive the requirements of the configured product and its role.
Evaluate the locked candidates in a deterministic order. A project can
allow a prebuilt implementation, require a source build or require a
specific binary. The selection result carries the reasons for accepting
or rejecting each candidate.

| Request | Decision |
| --- | --- |
| Ordinary GNU/Linux build | Match the target, libc baseline, compiler contract, C++ ABI, runtime linkage and required instrumentation. Prefer a compatible locked binary. |
| MSan with the Linux LLVM adapter | Select instrumented libc++ and libc++abi. The source recipe can reuse the pinned compiler-rt from the base package. Restrict the unwinder's instrumentation exception to its own objects. |
| Shared C++ runtime | Require matching shared library inputs and publish their deployment requirements. Keep this choice separate from how the application links `wire`. |
| `import std;` | Check support in the selected language mode and toolchain. Resolve the standard module sources from the selected runtime and compile the requested BMIs in the consuming configuration. |
| Incompatible binary with no permitted source | Fail before linking. Report the requesting product, the mismatched fields and the available candidates. |

Keep generic selection small. The resolver understands immutable candidates.
The native backend understands platforms and linkage. The C++ backend
interprets ABI and instrumentation requirements. The package recipe
supplies the actual build steps. A registry entry alone cannot establish
that two arbitrary C++ libraries are ABI compatible. Missing evidence
for a required property makes a binary ineligible.

For example, an MSan build might explain its decisions as follows.

```text
app [msan, x86_64-unknown-linux-gnu]
  wire → C++ standard library → libcxx@23.1.8-2
    required instrumentation    memory with origins
    binary instrumentation      none
    selected                    locked source recipe
    seed                        compiler-rt from the target archive
    std BMI                     unrequested
```

### Separate configuration identity from compatibility

The root selects values. Packages publish schema, defaults and requirements
for choices that must agree across a boundary. Consumers select products
such as `reflectcpp:json`. They can constrain a setting such as the public
result type. A conflict reports both requirements. The resolver never
silently promotes the entire workspace to a newer C++ standard.

An **ABI domain** groups the components that must agree on a binary
contract, for example libraries exchanging C++ objects and exceptions in
one process. Start conservatively with a single C++ domain per final
program and its participating shared libraries. Host generators and
independent executables have their own domains. An explicit C ABI boundary
needs a contract for representation, allocation and error handling before
allowing an independent C++ runtime behind it.

Keep three checks separate.

- **Can the binary participate in this domain?** Compare the declared
  target, calling convention, ABI settings, runtime family and explicit
  package requirements. Verify the actual selected closure again at link time.
- **Can this compiler load the BMI?** Key production conservatively on the
  compiler artifact, target, standard library, language mode, relevant
  flags, headers and imported BMIs. The compiler makes the final decision.
- **Can the executor reuse the action?** Require the full operation and
  input identities to match. ABI compatibility alone cannot justify a hit.

A configured product is immutable. Derive variants through named mappings
such as `for_execution`, `for_target_runtime` and `for_pic`. Each mapping
documents the settings it reads and preserves unknown settings until their
effects are understood. A runtime recipe with fixed optimization can share
a build between Debug and Release. Application BMIs can still differ.
Adding a sibling shared library can request a PIC variant. It cannot mutate
an existing static variant's macros, flags or module environment.

## How a request becomes compiler work

Compile the manifest defaults and explicit rules into the same typed
declarations. Keep artifact handles lazy. A consumer can ask for the
available names of a library before asking for any object bytes.

| Result | Contents | First consumer |
| --- | --- | --- |
| `HeaderInfo` | Ordered include roots, generated header handles and explicit header API definitions | Preprocessing environment |
| `ModuleInfo` | Advertised names, owners, allowed forwarding and deferred interface handles | Direct import lookup |
| `CompileResult` | Object, optional BMI, files needed to load it, debug and coverage side outputs | Importer, archiver or tooling |
| `NativeLinkInfo` | Owned objects, archive and shared variants, ordered dependencies and link options | Native link planner |
| `RuntimeInfo` | Loader requirements, shared objects, data files and destination names | Test, run or installation |
| `ToolInfo` | Executable, support tree and execution constraints | Generator, driver or linker action |

### Bind imports after scanning

Use stable logical keys such as `UnitId(package, component, path)` and
`ProductId(package, name)`. Pair them with an immutable variant identifier
for configured work. A key reads source content, driver identity and other
changeable facts through tracked dependencies. Intern the configuration
by value, so two requests for the same variant can share one computation.

The following pseudocode describes asynchronous queries. Calls through
`q` record edges. Pure transformations can project a small, comparable
value from a larger result.

```python
async def bindings(q, unit, variant):
    scan = await q.scan_opaque(unit, variant)
    names = q.project(scan, "required_names")
    scope = await q.import_scope(unit, variant)
    owners = await gather(*(q.owner(scope, name, variant) for name in names))
    interfaces = await gather(*(q.interface(owner) for owner in owners))
    return merge_load_closures(names, interfaces)

async def object_file(q, unit, variant):
    env = await q.environment(unit, variant)
    imports = await q.bindings(unit, variant) if env.scan_modules else {}
    plan = await q.compile_plan(unit, variant, env, imports, output="object")
    result = await q.execute(plan.action)
    return result.object
```

Here `scan_opaque` returns a handle. Only the projection of the required
names creates an observation of the scan contents in `bindings`. An
owner identifies a configured producer. It carries the producer's own
environment, so a consumer's local macros cannot change a dependency's
BMI. A lookup uses the importing module's identity for relative names.

The backend implements `interface` and `object_file` against a common
compile plan. When one invocation produces both, both queries refer to
the same action key. For a split plan a completed BMI action can unblock
the importer while code generation continues. Expose outputs only after
their producing action has succeeded.

The `wire` example makes the dependency order visible.

```text
Request check(app/src/main.cc)
  scan main.cc → wire
  resolve wire in app's direct scope
  scan wire.cppm → wire:api
  scan api.cppm → no imports
  produce BMI(wire:api) → BMI(wire) → check main.cc

Additional demand from build(app)
  compile main.cc with the selected interfaces
  compile decode.cc with BMI(wire:api)
  collect the interface objects and decode.o → libwire.a
  link main.o and libwire.a with the selected runtime
```

A declared name index can avoid opening unrelated packages. If ownership
is inferred, a scoped scan of candidates may be required before the first
lookup can prove uniqueness. Index construction must terminate using
declarations or scans that can run before the requested BMI exists.
Validate advertised names against compiler output. Track directory
membership and failed lookups so a new provider invalidates an old answer.
Report ambiguous names and cycles with both provider paths or the import
chain. A scan cannot grant permission to fetch an undeclared package.

Only the owner module can import its partitions. A plain implementation
unit `module wire;` also depends on the primary interface. The example's
`module wire:decode;` explicitly imports `:api`. The compiler can require
transitive BMIs to load `wire` even though the application may only
directly import `wire`. C++ re-export, build visibility and shared library
symbol visibility each need a separate check. Use source-aware diagnostics
for re-export policy when a scan describes only dependency names.

Allow an object-only implementation partition when the backend supports
that mode and the planner knows it is sufficient. Proving that a partition
has no importers in a full product requires a reverse index over the
configured module, including generated units. A partial request can defer
a separate BMI until an importer asks for it. If the compiler produces
both together, retain both outputs. Measure total compiler time as well
as time to the first usable BMI.

### Compile traditional sources in the same graph

The scanner and compiler use a single environment for each translation
unit (TU). It includes the target, toolchain, ordered search paths, local
definitions, generated inputs and flags that affect preprocessing. A C
source can bypass module scanning. An ordinary `.cc` file can import
modules. An explicit rule may opt out for known textual-only C++ sources.

A generated header is a dependency of the scan when it can influence an
import. Schedule its generator before scanning. If a generator in turn
requires the module it configures, diagnose the cycle and show the edge
to the generator. A host tool built from independent inputs can break it.

Start with complete declared header trees in the action input root.
For finer invalidation, record observed reads, failed lookups and search
order. A positive depfile alone misses a new file that shadows a previously
selected header or changes `__has_include`. Keep the conservative tree
dependency until the executor can validate these observations on replay.
Include a header dependency's macros only for consumers of its declared
header API. A module wrapper can keep its upstream macros private while
publishing a companion header for logging calls.

### Plan native links independently

Choose the requested delivery form and the corresponding object variants
before scheduling compilation. For a static archive, collect the objects
owned by its component and carry downstream link requirements separately.
At the final link, walk the selected native providers. Preserve ordering,
link groups and explicit retention of registration-only objects. Deduplicate
compatible producers by owner and variant. The linker may still need a
repeated archive or an ordered group to resolve symbols.

For a shared library, plan symbol exports and deployment alongside the
link. Reject conflicting runtime destinations and incompatible owners
in a domain. A library reached through two header-only wrappers still
appears in the native graph if either wrapper calls its functions.
A successful module scan cannot discover that edge.

Distribute interface sources and the inputs needed to compile them by
default. For a binary SDK, identify the **ABI owner** that supplies each
interface object's definitions. When the library owns the object, local
BMI reconstruction must exclude any newly emitted copy from the link.
This also applies to compilers that always emit an object alongside a
BMI. A source package builds both locally. The
[distribution study](module-build-queries.md#candidate-distribution-policy-and-abi-ownership)
covers the two ownership contracts.

A CMake or Autotools adapter can execute a pinned build and publish
headers, native libraries and runtime files. A Rust adapter can generate
CXX bridge declarations, compile each side independently and assign the
final link to one driver. For a C++ entry point, a single aggregate Rust
`staticlib` is a useful first integration. Both adapters must declare
their tools, target inputs and output trees. Treat an opaque build as one
coarse action until a finer adapter can expose its internal products.

## Extend the system through typed declarations

Keep the common path short. Layout inference and a Starlark adapter both
construct a `ComponentSpec`. The native backend consumes that specification
and returns the providers above. The adapter can change the source set or
add a generator while preserving the product's public identity.

For example, suppose the `wire` author adds a generated private header.
The manifest declares a `schema` dependency supplying a generator. A
proposed `wire/BUILD` uses a typed output handle.

```python
options = native.generate(
    name = "options",
    tool = native.exec_tool("@schema:generator"),
    inputs = ["wire.schema"],
    outputs = ["generated/wire/options.h"],
)

cpp.library(
    name = "wire",
    modules = ["wire"],
    srcs = glob(["src/**/*.cppm", "src/**/*.cc"]),
    private_headers = {"wire/options.h": options.file("generated/wire/options.h")},
)
```

The host records the directory listings observed by `glob`. It evaluates
the generator for the execution platform and exposes the output at the
declared include spelling. The adapter declares the edge during loading.
The planner can run the generator later when it needs the header.

Use three extension points with different authority.

| Extension | Can decide | Host responsibility |
| --- | --- | --- |
| Registry adapter | Release metadata, deterministic extraction, build overlay and product names | Integrity checks, resolution policy and lock publication |
| Starlark rule | Source groups, declared tools, generated files, native dependencies and requested variants | Validate handles and capabilities, construct tracked actions and check provider contracts |
| Compiled language backend | Scan protocol, interpretation of outputs, dynamic query dependencies and equality boundaries | Schedule queries, detect cycles, enforce platform and output ownership and manage the cache |

Initially compile trusted language backends into the Rust binary. Keep
Starlark evaluation deterministic. File reads go through tracked handles,
network acquisition goes through the resolver and subprocesses run as
actions. A generator with a dynamic output list can publish a directory
and a manifest. A host query reads that manifest, validates the entries
under the declared output root and requests the selected files. It cannot
use an entry to create a new package dependency. This gives extensions
late discovery for declared resources while keeping the evaluator out of
the scheduler's wait path.

A useful compatibility test is to replace an inferred library with a
Starlark declaration and compare the resulting compile commands, visible
imports, link plan and test discovery. A new compiler backend should be
able to supply the same results to the existing editor and native linker.

## Execution, storage and incremental correctness

The daemon serves requests over a local socket. Each request gets one
coherent workspace revision. Watch events mark inputs dirty. Reconcile
directory membership on overflow and recheck inputs that change while
being captured. Execute actions against immutable captured content. A
build can finish against its captured revision, but publishing a mutable
path such as the active compilation database requires a revision check.

Maintain three independent identities.

| Identity | Question | Reuse rule |
| --- | --- | --- |
| Query key and observed revisions | Does the planner need to recompute this value? | Compare the result visible to the reader. A new scan can have the same imports. |
| Action digest | Has this operation already run? | Hash the executable and support files, ordered arguments, working directory, environment, input tree, declared outputs and execution properties. |
| Content digest | Are these bytes available? | Verify the object in content-addressable storage before materializing it. |

For example, `Bindings` observes the names projected from an opaque scan
result. Compilation also reads the source and actual headers. A body edit
may leave `Bindings` valid while changing the object. An importer observes
the selected BMI and its load dependencies. Equality of the import list
alone cannot justify reusing that importer.

Keep planning, executing and publishing separate. For example, a link
plan can name `libwire.a` before that file exists. Resolving the handle
requests the archive and obtains its content digest. The executor can
now calculate the link action digest. If an edit recompiles `decode.cc`
but the resulting archive bytes remain identical, the link can hit the
cache. Asking to run the executable still needs a materialized file
even when all three computations are cached.

Start with a local executor, an on-disk action cache and a content store.
A daemon restart can discard the in-memory query graph and reuse verified
action results. Collect input handles before reserving CPU and memory.
Coalesce concurrent requests for the same action. Release a cancelled
client's interest while retaining work needed by other clients. Publish
successful outputs atomically after validating the entire output set.
A missing blob causes re-fetch or recomputation. Failed and cancelled
actions cannot publish a successful cache entry.

Use stable paths inside the execution root. Keep a separate mapping to
the user's checkout for diagnostics and editors. Before sharing BMIs,
move the producer workspace away and compile a fresh importer using the
restored files. A successful cache lookup with inaccessible embedded
paths still fails this test. Restrict actions that read untracked host
state to the local machine until their inputs are captured or covered
by an explicit environment contract.

Add Remote Execution API (REAPI) support at the executor boundary.
Local execution, local execution with a shared cache and worker execution
must consume the same action description for an equivalent environment.
Different worker images or implicit tool sets require distinct identities.
Use a machine-wide scheduler or a shared worker pool to bound aggregate
memory across worktrees. Reserve resources for nested build tools according
to their declared parallelism.

### Make the graph observable

Give each choice a structured reason and each edge an origin. Keep
presentation and timing data outside semantic equality. An explanation
should distinguish a query recomputation, an action-cache hit, an actual
compiler invocation and a file restored from storage.

- Formatting asks for owned source paths. Lint and editor tooling ask for
  configured compile commands and their generated prerequisites.
- Syntax checks ask for diagnostics. Module graph checks request scans,
  ownership and source-level checks where a scan lacks the required detail.
- Tests select runnable products. The project can enable inline tests in
  Debug and share those objects with the application. The link plan retains
  registration objects. Selecting a test changes compilation only when
  the project requests a distinct configuration.
- Installation requests the chosen deliverable, its deployment files and
  the interface reconstruction inputs promised to consumers.

## Implementation sequence and decision criteria

Start with a Rust workspace containing `engine`, `execution`, `native`,
`cpp`, `workspace` and a small CLI. Pin the DICE checkout in the prototype
and keep the first test corpus runnable through both implementations.
Delay the daemon, registry client and extension interpreter until the
planner can demonstrate useful work on a real application.

| Stage | Deliverable | Exit test |
| --- | --- | --- |
| 1. Local planner | One process with repeated transactions, an explicit owner table, installed Clang, immutable inputs, local processes and a static archive | Check `main.cc` before building `decode.o`. Build and run the example. Change an import and prove the old producer leaves the observed graph. |
| 2. Native correctness | Tracked directories and headers, generators, diagnostics, PIC, shared links and a GCC backend | Run the mutation cases below. Validate both backends against clean builds and run a binary SDK consumer outside the producer tree. |
| 3. Workspace and runtime | Locked catalog, source and binary alternatives, bootstrap compiler, variant selection and cross compilation | Restore a clean checkout from pins, reject mismatches, build both Linux architectures and exercise the MSan runtime. |
| 4. Extensions and tools | Starlark declarations, the daemon, editor queries, tests and an external native library adapter | Replace the inferred `wire` product with a rule, add a generated header and link an independently built C or Rust library. |
| 5. Shared execution | Persistent caching across roots, materialization, REAPI client and resource accounting | Build in A, remove A, reuse in B, switch configuration and switch back. Repeat on a worker and test eviction and cancellation. |

### Regression cases for the first implementation

| Mutation or request | Required observation |
| --- | --- |
| Edit only the body in `decode.cc` | Recompile its object. A changed object reaches the archive and final link. The interface and importer commands stay unchanged. |
| Export a constant from `:api`, use it in `main.cc` and change its value | Rebuild the affected interfaces. Recompile consumers whose observed BMI inputs change. Check the program's new result. |
| Change an import from A to B and then edit A | The importer observes B. A may still participate in a separate native link requirement. |
| Add an unrelated product or change a server-only lock entry | Compare the original product's commands and input digests. Its compilation semantics remain stable. |
| Add a shadowing header or a second visible owner | Re-evaluate the lookup and either select the correct header or report ambiguity with both paths. |
| Add a shared consumer to a static diamond | Request a suitable PIC variant while preserving the original static producer. Verify the final symbol owner. |
| Change only the runtime policy | Select the matching headers, standard module manifest, ABI libraries and deployment files together. Reject an unsupported combination. |
| Build an MSan configuration | Verify that a libc++ write clears poisoned shadow bytes and that a deliberate uninitialized read fails. Exercise each supported linkage mode and reject unsupported ones. |

Use [Tine's Buck2 workflow](buck2/README.md) as the baseline. Compare
identical sources, tools, flags, cache state and resource limits. Record
cold build time, warm no-op time, first usable BMI, single-file check
latency, compiler CPU time, peak memory, downloaded bytes and the number
of producers analyzed. Compare clean and incremental outputs before
interpreting speedups.

The first decision point is whether a single-file request can skip
unrelated producer analysis or downloads while retaining correct header
and native link behavior. The second is whether one configured graph can
explain runtime selection and detect ABI conflicts earlier than the
existing workflow. If the measurable gains come only from lock replay or
configuration diagnostics, those improvements belong in Tine's existing
frontend. Owning the executor also requires paying for cache correctness,
toolchain maintenance, deployment and multi-language linking.
