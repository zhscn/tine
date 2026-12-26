"""Register the workspace C++ compiler and the tools used by rules_cppm."""

load("//config:backend.bzl", "COMPILER")
load("//config:sdk.bzl", "TARGETS", "native_triple", "sdk_select")
load(":clang.bzl", "clang_toolchains")
load(":common.bzl", "common_toolchains")
load(":gcc.bzl", "gcc_toolchains")

def cpp_toolchains(*, register_python = True, **kwargs):
    """Register the workspace toolchains once in toolchains//:."""
    common_toolchains(register_python)
    compiler = {"clang": clang_toolchains, "gcc": gcc_toolchains}[COMPILER]
    inputs = {"runtime_sources": "sdk_sources"}
    if TARGETS:
        if COMPILER != "clang" or host_info().os.is_macos:
            fail("SDK profiles require Clang on Linux")
        for key, sdk in TARGETS.items():
            if getattr(sdk, "linkage", "static") not in ["static", "shared"]:
                fail(key + ": linkage must be static or shared")
            if not sdk.sysroot and sdk.triple != native_triple():
                fail(key + ": cross-compilation requires a sysroot")
        for key in ("target_triple", "sysroot", "runtime_prefix", "runtime_linkage"):
            if key in kwargs:
                fail("SDK profiles already configure " + key)
        _input(name = "sdk_runtime", archive = sdk_select({k: t.runtime for k, t in TARGETS.items()}))
        _input(name = "sdk_sysroot", archive = sdk_select({k: t.sysroot for k, t in TARGETS.items()}))
        kwargs["runtime_prefix"] = ":sdk_runtime"
    else:
        inputs.update({"runtime_prefix": "sdk_runtime", "sysroot": "sdk_sysroot"})
    for key, name in inputs.items():
        value = kwargs.get(key)
        if type(value) == "string" and (value.startswith(":") or "//" in value):
            _input(name = name, archive = value)
            kwargs[key] = ":" + name
    compiler(**kwargs)

def _input_impl(ctx):
    if not ctx.attrs.archive:
        fail("The selected SDK uses the host sysroot")
    return [ctx.attrs.archive[DefaultInfo]]

# Select the artifact in the target configuration, then unpack the immutable
# archive once on the execution platform, independent of application flags.
_input = rule(impl = _input_impl, attrs = {"archive": attrs.option(attrs.exec_dep(), default = None)})
