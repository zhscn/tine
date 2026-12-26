"""Register the workspace C++ compiler and the tools used by rules_cppm."""

load("//config:backend.bzl", "COMPILER")
load("//config:sdk.bzl", "TARGETS", "sdk_select")
load(":clang.bzl", "clang_toolchains")
load(":common.bzl", "common_toolchains")
load(":gcc.bzl", "gcc_toolchains")

def cpp_toolchains(*, register_python = True, **kwargs):
    """Register the workspace toolchains once in toolchains//:."""
    common_toolchains(register_python)
    compiler = {"clang": clang_toolchains, "gcc": gcc_toolchains}[COMPILER]
    if TARGETS:
        if host_info().os.is_macos:
            fail("Managed SDKs require Linux")
        if COMPILER != "clang":
            fail("A locked LLVM SDK requires the Clang workspace preset")
        for key in ("prefix", "target_triple", "sysroot", "distribution", "runtime_prefix", "runtime_sources", "runtime_linkage"):
            if key in kwargs:
                fail("Duplicate SDK input in tine.toml and cpp_toolchains(): " + key)
        kwargs = kwargs | _sdk_tools()
    compiler(**kwargs)

def _input_impl(ctx):
    if not ctx.attrs.archive:
        fail("The selected SDK uses the host sysroot")
    return [ctx.attrs.archive[DefaultInfo]]

# Select the artifact in the target configuration, then unpack the immutable
# archive once on the execution platform, independent of application flags.
_input = rule(impl = _input_impl, attrs = {"archive": attrs.option(attrs.exec_dep(), default = None)})

def _sdk_tools():
    archives = {}

    def archive(role, profile = None):
        section = "tine.sdk" + ("." + profile if profile else "")
        digest = read_root_config(section, role + "_sha256")
        if not digest:
            return None
        if digest not in archives:
            name = "archive_" + digest
            native.http_archive(
                name = name,
                urls = [read_root_config(section, role + "_url")],
                sha256 = digest,
                has_content_based_path = True,
            )
            archives[digest] = ":" + name
        return archives[digest]

    tools = {"distribution": ":sdk_compiler", "runtime_prefix": ":sdk_runtime"}
    _input(name = "sdk_compiler", archive = archive("compiler"))
    _input(name = "sdk_runtime", archive = sdk_select({k: archive("runtime", k) for k in TARGETS}))
    sources = archive("sources")
    if sources:
        _input(name = "sdk_sources", archive = sources)
        _input(name = "sdk_sysroot", archive = sdk_select({k: archive("sysroot", k) for k in TARGETS}))
        tools["runtime_sources"] = ":sdk_sources"
    return tools
