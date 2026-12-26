"""Prelude support tools shared by the Clang and GCC toolchains."""

load("@prelude//cxx:cxx_toolchain_types.bzl", "BinaryUtilitiesInfo", "CCompilerInfo", "CxxCompilerInfo", "CxxPlatformInfo", "CxxToolchainInfo", "LinkerInfo", "RuntimeDependencyHandling")
load("@prelude//cxx:debug.bzl", "SplitDebugMode")
load("@prelude//tests:test_toolchain.bzl", "noop_test_toolchain")
load("@prelude//toolchains:genrule.bzl", "system_genrule_toolchain")
load("@prelude//toolchains:python.bzl", "system_python_bootstrap_toolchain")
load("@prelude//toolchains:remote_test_execution.bzl", "remote_test_execution_toolchain")
load("@rules_cppm//:toolchain.bzl", "toolchain_root")
load("//config:backend.bzl", "CONSTRAINTS")

def shared_cache():
    return read_root_config("build", "execution_platforms") == "//buck/platforms:cache"

def config_value(axis, settings, default = []):
    config = get_root_cell_name() + "//buck/config:"
    values = {config + "{}[{}]".format(axis, key): value for key, value in settings.items()}
    values["DEFAULT"] = default
    return select(values)

def project_flags(standard, sanitizer_flags):
    """Shared driver, compile and C++ defaults for both compiler families."""
    if standard not in ["20", "23", "26"]:
        fail("Expected C++ standard 20, 23 or 26")
    if sanitizer_flags == None:
        sanitizer_flags = ["-fno-omit-frame-pointer", "-fno-sanitize-recover=all"]
    return struct(
        driver = ["-pthread"] + config_value("sanitizer", {
            name: ["-fsanitize=" + name] for name in ["address", "thread", "undefined", "leak"]
        }),
        compile = config_value("compilation_mode", {
            "debug": ["-g"],
            "opt": ["-O2", "-g0", "-DNDEBUG"],
        }) + config_value("sanitizer", {"none": []}, sanitizer_flags),
        cxx = ["-std=c++" + standard] + config_value("exceptions", {"off": ["-fno-exceptions"]}) + config_value("rtti", {"off": ["-fno-rtti"]}),
    )

def common_toolchains(register_python):
    system_genrule_toolchain(name = "genrule", visibility = ["PUBLIC"])
    if register_python:
        system_python_bootstrap_toolchain(name = "python_bootstrap", visibility = ["PUBLIC"])
    noop_test_toolchain(name = "test", visibility = ["PUBLIC"])
    remote_test_execution_toolchain(name = "remote_test_execution", visibility = ["PUBLIC"])

def _fields(info, **overrides):
    # Preserve all fields supplied by Prelude's system and archive toolchains.
    return {k: getattr(info, k) for k in dir(info)} | overrides

def _configured_cxx(ctx):
    base = ctx.attrs.base[CxxToolchainInfo]
    platform = ctx.attrs.base[CxxPlatformInfo]
    if ctx.attrs.upload:
        base = CxxToolchainInfo(**_fields(
            base,
            c_compiler_info = CCompilerInfo(**_fields(base.c_compiler_info, allow_cache_upload = True)),
            cxx_compiler_info = CxxCompilerInfo(**_fields(base.cxx_compiler_info, allow_cache_upload = True)),
        ))
    if ctx.attrs.runtime_dependency_handling:
        base = CxxToolchainInfo(**_fields(
            base,
            runtime_dependency_handling = RuntimeDependencyHandling(ctx.attrs.runtime_dependency_handling),
        ))
    if ctx.attrs.split:
        if ctx.attrs.lto or base.cxx_compiler_info.supports_content_based_paths:
            fail("split_dwarf requires no_lto and fixed object paths")
        root = toolchain_root(ctx.attrs.prefix, ctx.attrs.distribution)
        dwp = RunInfo(args = cmd_args(root, format = "{}/bin/llvm-dwp"))
        # Prelude tracks original native objects as debug inputs for thin archives.
        base = CxxToolchainInfo(**_fields(
            base,
            split_debug_mode = SplitDebugMode("single"),
            binary_utilities_info = BinaryUtilitiesInfo(**_fields(base.binary_utilities_info, dwp = dwp)),
            linker_info = LinkerInfo(**_fields(base.linker_info, archive_contents = "thin")),
        ))
    if ctx.attrs.gcno:
        base = CxxToolchainInfo(**_fields(base, gcno_files = True))
    return [DefaultInfo(), base, platform]

_configured_toolchain = rule(
    impl = _configured_cxx,
    is_toolchain_rule = True,
    attrs = {
        "upload": attrs.bool(),
        "settings": attrs.dict(attrs.string(), attrs.string()),
        "runtime_info": attrs.dict(attrs.string(), attrs.string()),
        "base": attrs.toolchain_dep(providers = [CxxToolchainInfo, CxxPlatformInfo]),
        "prefix": attrs.option(attrs.string(), default = None),
        "distribution": attrs.option(attrs.exec_dep(), default = None),
        "runtime_dependency_handling": attrs.option(attrs.enum(RuntimeDependencyHandling.values()), default = None),
        "split": attrs.bool(),
        "lto": attrs.bool(),
        "gcno": attrs.bool(),
    },
)

def configured_toolchain(prefix = None, distribution = None, gcc = False, runtime_dependency_handling = None, runtime_info = {}):
    _configured_toolchain(
        name = "cxx",
        base = ":cxx_base",
        upload = shared_cache(),
        # Buck2 omits implicit constraint defaults from configuration_info().
        settings = {
            axis: config_value(axis, {value: value for value in values}, values[0])
            for axis, values in CONSTRAINTS.items()
        },
        runtime_info = runtime_info,
        runtime_dependency_handling = runtime_dependency_handling,
        prefix = prefix,
        distribution = distribution,
        split = False if gcc else config_value("split_dwarf", {"on": True}, False),
        lto = config_value("lto", {"none": False}, True),
        gcno = config_value("coverage", {"on": gcc}, False),
        visibility = ["PUBLIC"],
    )
