"""Register the workspace C++ compiler and the tools used by rules_cppm."""

load("//config:backend.bzl", "COMPILER")
load(":clang.bzl", "clang_toolchains")
load(":common.bzl", "common_toolchains")
load(":gcc.bzl", "gcc_toolchains")

def cpp_toolchains(*, register_python = True, **kwargs):
    """Register the workspace toolchains once in toolchains//:."""
    common_toolchains(register_python)
    compiler = {"clang": clang_toolchains, "gcc": gcc_toolchains}[COMPILER]
    compiler(**kwargs)
