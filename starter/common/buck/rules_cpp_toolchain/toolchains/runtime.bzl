"""Build a target runtime with the host compiler before configuring C++ actions."""

load("@rules_cppm//:toolchain.bzl", "toolchain_root")
load("//config:sdk.bzl", "TARGETS", "native_triple", "platform_constraints", "sdk_select")
load(":common.bzl", _select = "config_value")

def _runtime_cfg_impl(ctx):
    ignored = [dep[ConstraintSettingInfo].label for dep in ctx.attrs.ignore]

    def project(platform):
        cfg = platform.configuration
        return PlatformInfo(label = platform.label, configuration = ConfigurationInfo(
            constraints = {k: v for k, v in cfg.constraints.items() if k not in ignored},
            values = cfg.values,
        ))

    return [DefaultInfo(), TransitionInfo(impl = project)]

_runtime_cfg = rule(
    impl = _runtime_cfg_impl,
    attrs = {"ignore": attrs.list(attrs.dep())},
    is_configuration_rule = True,
)

def _selected_impl(ctx):
    return [DefaultInfo(default_output = ctx.attrs.runtime[DefaultInfo].default_outputs[0])]

_selected = rule(
    impl = _selected_impl,
    attrs = {"runtime": attrs.transition_dep(cfg = "toolchains//:runtime_cfg")},
)

_BUILD = """
set -euo pipefail
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
src=$1
if [[ -f $src ]]; then
    mkdir "$work/src"
    tar -xf "$src" -C "$work/src"
    src=$work/src
fi
export CLANGUP_PREFIX=$(realpath "$2")
export CLANGUP_JOBS=$6
unset CLANGUP_SOURCE
bash "$src/build-linux.sh" "$3" "$4" "$5" "$work/build" "${@:7}" >"$work/build.log" 2>&1 || {
    tail -80 "$work/build.log" >&2
    exit 1
}
lib=$5/lib/$3
manifest=$("$CLANGUP_PREFIX/bin/clang++" --target="$3" --sysroot="$4" -stdlib=libc++ -B"$lib" -print-library-module-manifest-path)
if ! [[ "$manifest" -ef "$lib/libc++.modules.json" ]]; then
    echo "Clang selected $manifest instead of $lib/libc++.modules.json" >&2
    exit 1
fi
"""

def _build_impl(ctx):
    a = ctx.attrs
    src = a.src or a.local_src
    if not src or not a.triple or not a.sysroot:
        fail("Building libc++ requires runtime_sources, target_triple and sysroot in cpp_toolchains()")
    if a.seed and not a.triple.endswith("-linux-gnu"):
        fail("MSan requires a glibc sysroot")
    if a.jobs < 1:
        fail("runtime_jobs must be positive")
    out = ctx.actions.declare_output("runtime", dir = True)
    cmd = cmd_args(
        "/bin/bash", "-c", _BUILD, "build-runtime",
        src, toolchain_root(a.prefix, a.distribution), a.triple,
        a.sysroot, out.as_output(), str(a.jobs),
    )
    if a.seed:
        cmd.add("--msan", a.seed, a.linkage)
    # A worker image supplies CMake, Ninja and the other host programs.
    ctx.actions.run(
        cmd,
        category = "llvm_runtime",
        local_only = not a.environment,
        allow_cache_upload = bool(a.environment),
        env = {"TINE_RUNTIME_ENVIRONMENT": a.environment},
    )
    return [DefaultInfo(default_output = out)]

_build = rule(
    impl = _build_impl,
    attrs = {
        "prefix": attrs.option(attrs.string(), default = None),
        "distribution": attrs.option(attrs.exec_dep(), default = None),
        "src": attrs.option(attrs.source(allow_directory = True), default = None),
        "local_src": attrs.option(attrs.string(), default = None),
        "triple": attrs.string(),
        "sysroot": attrs.option(attrs.arg(), default = None),
        "environment": attrs.string(),
        "linkage": attrs.enum(["static", "shared"], default = "static"),
        "jobs": attrs.int(),
        "seed": attrs.option(attrs.arg(), default = None),
    },
)

def sdk_path(value):
    if not value or value.startswith("/"):
        return value
    if not value.startswith(":") and "//" not in value:
        fail("Expected an absolute path or a Buck2 label, got " + value)
    return "$(location {})".format(value)

def _paths(root, triple, sysroot, linkage):
    lib = root + "/lib/" + triple
    # rules_cppm queries the manifest with the compile flags, before linking.
    driver = ["-B" + lib]
    if sysroot:
        driver.append("--gcc-toolchain=" + sysroot + "/usr")
    includes = ["-nostdinc++", "-isystem" + root + "/include/" + triple + "/c++/v1", "-isystem" + root + "/include/c++/v1"]
    link = ["-L" + lib, "-resource-dir=" + root + "/resource"]
    if linkage == "static":
        link.extend(["-static-libgcc", "-static-libstdc++"])
        if triple.endswith("-musl"):
            link.append("-static")
    else:
        link.append("-Wl,-rpath-link," + lib)
    return struct(compile = driver + ["-isystem" + root + "/include"], cxx = includes, link = driver + link)

def target_flags(triple, sysroot):
    return (["--target=" + triple] if triple else []) + (["--sysroot=" + sysroot] if sysroot else [])

def _profile(triple, root, linkage, cpu = ""):
    path = sdk_path(root)
    return struct(
        triple = triple,
        root = path or None,
        linkage = linkage,
        cpu = cpu,
        flags = target_flags(triple, path) + (["-march=" + cpu] if cpu else []),
        compatible = platform_constraints(triple) if "-linux-" in triple else [],
    )

def _field(rows, key):
    if not TARGETS:
        return getattr(rows["local"], key)
    return sdk_select({k: getattr(v, key) for k, v in rows.items()})

def runtime_flags(prefix, distribution, triple, sysroot, prebuilt, sources, jobs, linkage, environment):
    if linkage not in ["static", "shared"]:
        fail("runtime_linkage must be static or shared")
    if not TARGETS and prebuilt and not sysroot and triple != native_triple():
        fail("A cross runtime requires target_triple and sysroot")
    if environment and (not distribution or (not sysroot and not TARGETS) or not sources or
                        any([path.startswith("/") for path in [sysroot, sources, prebuilt] if path])):
        fail("runtime_environment requires artifact inputs for distribution, sysroot, runtime_sources and any runtime_prefix")

    profiles = {k: _profile(t.triple, ":sdk_sysroot" if t.sysroot else None, getattr(t, "linkage", "static"), getattr(t, "cpu", "")) for k, t in TARGETS.items()}
    if not profiles:
        profiles = {"local": _profile(triple, sysroot, linkage)}

    prebuilt = sdk_path(prebuilt)
    config = get_root_cell_name() + "//buck/config:"
    # Select the MSan variant before dropping application-only constraints.
    _runtime_cfg(
        name = "runtime_cfg",
        ignore = [config + axis for axis in [
            "compilation_mode", "coverage", "exceptions", "hardening", "lto", "non_cascading",
            "rtti", "runtime", "sanitizer", "split_dwarf", "stdlib", "linker", "rtlib", "unwindlib",
        ]],
    )
    local_src = sources if sources and sources.startswith("/") else None
    args = dict(
        prefix = prefix,
        distribution = distribution,
        src = None if local_src else sources,
        local_src = local_src,
        triple = _field(profiles, "triple"),
        sysroot = _field(profiles, "root"),
        environment = environment,
        jobs = jobs,
    )
    _build(name = "runtime_base", **args)
    _build(name = "runtime_msan", linkage = _field(profiles, "linkage"), seed = prebuilt or "$(location :runtime_base)", **args)
    _selected(name = "runtime", runtime = _select("sanitizer", {"memory": ":runtime_msan"}, ":runtime_base"))

    built = {k: _paths("$(location :runtime)", p.triple, p.root, p.linkage) for k, p in profiles.items()}
    default = {k: _paths(prebuilt, p.triple, p.root, p.linkage) for k, p in profiles.items()} if prebuilt else {}

    def choose(source, normal, msan = None):
        return _select("sanitizer", {"memory": msan if msan != None else source}, _select("runtime", {"source": source}, normal))

    def flags(key):
        return choose(_field(built, key), _field(default, key) if default else [])

    def select_runtime(managed, host):
        return managed if prebuilt else choose(managed, host)

    return struct(
        info = {
            "profile": sdk_select({k: k for k in TARGETS}) if TARGETS else "",
            "triple": _field(profiles, "triple"),
            "cpu_isa": _field(profiles, "cpu"),
            "linkage": select_runtime(_field(profiles, "linkage"), ""),
            "strategy": choose("source", "prebuilt" if prebuilt else "system", "msan"),
        },
        target = _field(profiles, "flags"),
        compatible = _field(profiles, "compatible"),
        compile = flags("compile"),
        cxx = flags("cxx"),
        link = flags("link"),
        select_runtime = select_runtime,
    )
