"""One compiler family for the workspace constraints, presets and toolchains."""

load(":clang.bzl", clang_constraints = "CONSTRAINTS", clang_aliases = "backend_aliases")
load(":gcc.bzl", gcc_constraints = "CONSTRAINTS", gcc_aliases = "backend_aliases")

COMPILER = read_root_config("rules_cppm", "compiler", "clang")

def _family(clang, gcc):
    if COMPILER == "clang":
        return clang
    if COMPILER == "gcc":
        return gcc
    fail("Expected [rules_cppm] compiler = clang or gcc, got " + COMPILER)

_BACKEND = _family(clang_constraints, gcc_constraints)
CONSTRAINTS = _BACKEND | {
    "compilation_mode": ["debug", "opt", "fastbuild"],
    "sanitizer": ["none", "address", "thread", "undefined", "leak"] + (["memory"] if "runtime" in _BACKEND else []),
    "exceptions": ["on", "off"],
    "rtti": ["on", "off"],
    "coverage": ["off", "on"],
}
backend_aliases = _family(clang_aliases, gcc_aliases)
