"""One compiler family for the workspace constraints, presets and toolchains."""

load(":clang.bzl", clang_constraints = "CONSTRAINTS", clang_aliases = "backend_aliases")
load(":gcc.bzl", gcc_constraints = "CONSTRAINTS", gcc_aliases = "backend_aliases")

COMPILER = read_root_config("tine", "compiler", "clang")

def _family(clang, gcc):
    if COMPILER == "clang":
        return clang
    if COMPILER == "gcc":
        return gcc
    fail("Expected [tine] compiler = clang or gcc, got " + COMPILER)

CONSTRAINTS = _family(clang_constraints, gcc_constraints)
backend_aliases = _family(clang_aliases, gcc_aliases)
