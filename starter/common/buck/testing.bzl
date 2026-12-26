"""Build a public module and register its tests in the development workspace."""

load("@rules_cppm//:defs.bzl", "cxx_module", "cxx_module_binary")

def set_inline_tests(enabled):
    """Override the default inline test policy for this package tree."""
    write_package_value("cpp.inline_tests", enabled, overwrite = True)

def project_module(
        name,
        srcs,
        module = None,
        *,
        unit = "unit",
        integration = "integration",
        integration_srcs = [],
        integration_deps = [],
        integration_env = {},
        integration_remote_execution = None,
        deps = [],
        exported_deps = [],
        preprocessor_flags = [],
        tests = [],
        target_compatible_with = [],
        **kwargs):
    """Share the module build between its application and Debug unit runner."""
    # Buck2 resolves loads and cell names before it selects a configuration.
    # Keep test-only labels out of every rule registered in a dependency cell.
    local = get_cell_name() == get_root_cell_name()
    runner_options = {key: kwargs[key] for key in ["modifiers", "resources", "link_style"] if key in kwargs}
    if local and integration_srcs:
        binary = name + "-test"
        cxx_module_binary(
            name = binary,
            srcs = integration_srcs,
            deps = [":" + name, "gtest//:gtest_main"] + integration_deps,
            target_compatible_with = target_compatible_with,
            **runner_options
        )
        native.sh_test(
            name = integration,
            test = ":" + binary,
            remote_execution = integration_remote_execution,
            env = {"GTEST_FAIL_IF_NO_TEST_LINKED": "1"} | integration_env,
            labels = ["integration", "buck2_run_from_project_root"],
            target_compatible_with = target_compatible_with,
            **{key: kwargs[key] for key in ["modifiers"] if key in kwargs}
        )
        tests = tests + [":" + integration]

    if local and unit != None and read_package_value("cpp.inline_tests") != False:
        debug = get_root_cell_name() + "//buck/config:compilation_mode[debug]"
        compatible = target_compatible_with + [debug]
        runtime = ["mtest//:mtest", "mtest//:macros"]
        # Mach-O section names are limited to 16 bytes.
        section = "t" + sha256(module or name)[:15]
        flag = '-DMTEST_SECTION="' + section + '"'

        # Only the runner needs objects that contain nothing but registrations.
        archive = ":" + name + "[static-pic]"
        native.prebuilt_cxx_library(
            name = unit + "-archive",
            static_lib = archive,
            static_pic_lib = archive,
            preferred_linkage = "static",
            link_whole = True,
            exported_linker_flags = kwargs.get("exported_linker_flags", []),
            exported_post_linker_flags = kwargs.get("exported_post_linker_flags", []),
            target_compatible_with = compatible,
        )
        native.cxx_test(
            name = unit,
            srcs = ["mtest//:main.cc"],
            deps = [":" + unit + "-archive"] + deps + exported_deps + runtime,
            compiler_flags = [flag],
            labels = ["unit", "buck2_run_from_project_root"],
            linker_flags = select({"config//os:macos": [], "DEFAULT": ["-Wl,-z,nostart-stop-gc"]}),
            target_compatible_with = compatible,
            **runner_options
        )
        deps = deps + select({debug: runtime, "DEFAULT": []})
        preprocessor_flags = preprocessor_flags + select({debug: ["-DENABLE_TEST=1", flag], "DEFAULT": []})
        tests = tests + select({debug: [":" + unit], "DEFAULT": []})

    cxx_module(
        name = name,
        srcs = srcs,
        module = module,
        deps = deps,
        exported_deps = exported_deps,
        preprocessor_flags = preprocessor_flags,
        tests = tests if local else [],
        target_compatible_with = target_compatible_with,
        **kwargs
    )
