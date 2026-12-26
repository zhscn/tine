"""Select one set of driver flags for Prelude, the scanner and libc++."""

load("@prelude//cxx:cxx_toolchain_types.bzl", "LinkerType")
load("@prelude//toolchains:cxx.bzl", "CxxToolsInfo", "cxx_tools_info_toolchain", "system_cxx_toolchain")
load(":common.bzl", "configured_toolchain", "project_flags", "shared_cache", _select = "config_value")
load("@rules_cppm//:toolchain.bzl", "module_toolchain", "toolchain_root")
load("//config:sdk.bzl", "native_triple")
load(":runtime.bzl", "runtime_flags", "sdk_path", "target_flags")

def _llvm_tools_impl(ctx):
    root = toolchain_root(None, ctx.attrs.distribution)

    def tool(name):
        return cmd_args(root, format = "{}/bin/" + name)

    return [
        DefaultInfo(),
        CxxToolsInfo(
            compiler = tool("clang"),
            compiler_type = "clang",
            cxx_compiler = tool("clang++"),
            asm_compiler = tool("clang"),
            asm_compiler_type = "clang",
            archiver = tool("llvm-ar"),
            archiver_type = "gnu",
            linker = tool("clang++"),
            linker_type = LinkerType("darwin" if host_info().os.is_macos else "gnu"),
        ),
    ]

# Prelude configures this target and its distribution for the execution platform.
_llvm_tools = rule(impl = _llvm_tools_impl, attrs = {"distribution": attrs.dep()})

def clang_toolchains(
        prefix = None,
        standard = "23",
        compile_flags = [],
        c_flags = [],
        cxx_flags = [],
        link_flags = [],
        sysroot = "",
        target_triple = "",
        runtime_prefix = None,
        runtime_sources = None,
        runtime_jobs = 4,
        runtime_linkage = "static",
        runtime_environment = "",
        link_style = "static",
        runtime_dependency_handling = "symlink",
        distribution = None,
        post_link_flags = [],
        link_ordering = None,
        supports_content_based_paths = False,
        gc_sections = True,
        sanitizer_flags = None):
    """Register the project C++ toolchain and matching named-module tools."""
    flags = project_flags(standard, sanitizer_flags)
    if distribution != None:
        if prefix != None:
            fail("Specify either prefix or distribution, not both")
        _llvm_tools(name = "llvm_tools", distribution = distribution)
        register = cxx_tools_info_toolchain
        tools = {"cxx_tools_info": ":llvm_tools"}
    else:
        if prefix == None:
            prefix = read_root_config("rules_cppm", "llvm_prefix", "/usr")
        if not prefix.startswith("/"):
            fail("Expected an absolute LLVM prefix")
        llvm = prefix + "/bin/"
        register = system_cxx_toolchain
        tools = {
            "compiler_type": "clang",
            "compiler": llvm + "clang",
            "cxx_compiler": llvm + "clang++",
            "linker": llvm + "clang++",
            "archiver": llvm + "llvm-ar",
            "ranlib": llvm + "llvm-ranlib",
            "nm": llvm + "llvm-nm",
        }
    if runtime_prefix and not target_triple and not sysroot:
        target_triple = native_triple()
    runtime = _select("stdlib", {"libc++": ["-stdlib=libc++"], "libstdc++": ["-stdlib=libstdc++"]})
    common = flags.driver + _select("lto", {
        "thin": ["-flto=thin"],
        "full": ["-flto=full"],
    })
    common = common + _select("coverage", {"on": ["-fprofile-instr-generate=.coverage/%m-%p.profraw"]})
    if host_info().os.is_macos:
        if runtime_sources or runtime_prefix:
            fail("Split LLVM runtimes require Linux")
        sdk = struct(target = target_flags(target_triple, sdk_path(sysroot)), compile = [], cxx = [], link = [])
    else:
        sdk = runtime_flags(prefix, distribution, target_triple, sysroot, runtime_prefix, runtime_sources, runtime_jobs, runtime_linkage, runtime_environment)
        common = common + _select("sanitizer", {"memory": ["-fsanitize=memory"]})
        compile_flags = _select("sanitizer", {
            "memory": ["-fsanitize-memory-track-origins=2"],
        }) + compile_flags
    common = sdk.target + common
    compile = common + flags.compile + sdk.compile
    if gc_sections:
        compile = compile + ["-ffunction-sections", "-fdata-sections"]
        strip_flag = "-Wl,-dead_strip" if host_info().os.is_macos else "-Wl,--gc-sections"
        link_flags = [strip_flag] + link_flags
    compile = compile + _select("coverage", {"on": ["-fcoverage-mapping"]})
    compile = compile + _select("split_dwarf", {"on": ["-g", "-gsplit-dwarf=single"]})
    hardening = _select("hardening", {
        mode: ["-D_LIBCPP_HARDENING_MODE=_LIBCPP_HARDENING_MODE_" + mode.upper()]
        for mode in ["none", "fast", "extensive", "debug"]
    })
    cxx = compile + sdk.cxx + flags.cxx + runtime + _select("stdlib", {"libc++": hardening})
    # A cached PCM can outlive the workspace that supplied its headers.
    if shared_cache() or read_root_config("build", "execution_platforms") == "//buck/platforms:remote":
        cxx = cxx + ["-Xclang", "-fmodules-embed-all-files"]
    if host_info().os.is_macos:
        config = get_root_cell_name() + "//buck/config:"
        tools["target_compatible_with"] = [
            config + "linker[system]",
            config + "rtlib[compiler-rt]",
            config + "unwindlib[libunwind]",
            config + "split_dwarf[off]",
        ]
        unwindlib = "libunwind"
        link = common + runtime + link_flags
    else:
        unwind_dir = read_root_config("rules_cppm", "libunwind_dir", "")
        config = get_root_cell_name() + "//buck/config:"
        required = [
            config + "stdlib[libc++]",
            config + "linker[lld]",
            config + "rtlib[compiler-rt]",
        ] + _select("unwindlib", {"auto": []}, [config + "unwindlib[libunwind]"])
        tools["target_compatible_with"] = sdk.compatible + sdk.select_runtime(required, [])
        unwindlib = sdk.select_runtime("libunwind", _select("unwindlib", {"libunwind": "libunwind"}, "libgcc"))
        unwinder = _select("unwindlib", {
            "libunwind": ["--unwindlib=libunwind"] + (["-L" + unwind_dir] if unwind_dir else []),
        }, ["--unwindlib=libgcc"])
        # Prelude selects LLD for Clang on Linux.
        link = _select("linker", {"system": ["-fuse-ld=ld"]}) + common + runtime + sdk.link + _select("rtlib", {
            "compiler-rt": ["--rtlib=compiler-rt"],
            "libgcc": ["--rtlib=libgcc"],
        }) + sdk.select_runtime(["--unwindlib=libunwind"], unwinder) + link_flags
    register(
        name = "cxx_base",
        c_flags = compile + compile_flags + c_flags,
        cxx_flags = cxx + compile_flags + cxx_flags,
        link_flags = link,
        link_style = link_style,
        link_ordering = link_ordering,
        post_link_flags = post_link_flags,
        supports_content_based_paths = supports_content_based_paths,
        visibility = ["PUBLIC"],
        **tools
    )
    configured_toolchain(
        prefix = prefix,
        distribution = distribution,
        runtime_dependency_handling = runtime_dependency_handling,
        runtime_info = {
            "compiler": "clang",
            "unwindlib": unwindlib,
            "standard": standard,
        } | ({"strategy": "system"} if host_info().os.is_macos else sdk.info),
    )
    module_toolchain(
        name = "modules",
        prefix = prefix,
        distribution = distribution,
        experimental_non_cascading = _select("non_cascading", {"on": True}, False),
        visibility = ["PUBLIC"],
    )
