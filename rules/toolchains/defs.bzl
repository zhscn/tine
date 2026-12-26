"""Register the workspace C++ compiler and the tools used by rules_cppm."""

load("//config:backend.bzl", "COMPILER")
load(":clang.bzl", "clang_toolchains")
load(":common.bzl", "common_toolchains")
load(":gcc.bzl", "gcc_toolchains")

def cpp_toolchains(*, register_python = True, **kwargs):
    """Register the workspace toolchains once in toolchains//:."""
    common_toolchains(register_python)
    compiler = {"clang": clang_toolchains, "gcc": gcc_toolchains}[COMPILER]
    sdk = _sdk_tools()
    for key in sdk:
        if key in kwargs:
            fail("Duplicate SDK input in tine.toml and cpp_toolchains(): " + key)
    compiler(**(sdk | kwargs))

def _sdk_tools():
    target = read_root_config("tine.sdk", "target")
    if not target:
        return {}
    if COMPILER != "clang":
        fail("A locked LLVM SDK requires the Clang workspace preset")
    tools = {
        "target_triple": target,
        "runtime_linkage": read_root_config("tine.sdk", "linkage", "static"),
    }
    for name, attr in {
        "compiler": "distribution",
        "runtime": "runtime_prefix",
        "sysroot": "sysroot",
        "sources": "runtime_sources",
    }.items():
        url = read_root_config("tine.sdk", name + "_url")
        if url:
            native.http_archive(
                name = "sdk_" + name,
                urls = [url],
                sha256 = read_root_config("tine.sdk", name + "_sha256"),
            )
            tools[attr] = ":sdk_" + name
    return tools
