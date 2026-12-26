load(
    "@prelude//cfg/modifier:cfg_constructor.bzl",
    "cfg_constructor_post_constraint_analysis",
    "cfg_constructor_pre_constraint_analysis",
)
load(
    "@prelude//cfg/modifier:common.bzl",
    "MODIFIER_METADATA_KEY",
    "get_tagged_modifiers",
    "resolve_alias",
    "tagged_modifiers_to_json",
)
load("@prelude//cfg/modifier:types.bzl", "ModifierPackageLocation")

load(":backend.bzl", "CONSTRAINTS", "backend_aliases")
load(":sdk.bzl", "DEFAULT", "TARGETS", "sdk_modifiers")

def _expand(entries, presets):
    return [label for entry in entries for label in resolve_alias(entry, presets)]

def cpp_aliases(aliases = {}):
    """Return default modifiers and optional project presets for a configuration constructor."""
    config = get_root_cell_name() + "//buck/config:"
    defaults = {
        "dbg": config + "compilation_mode[dbg]",
        "opt": config + "compilation_mode[opt]",
        "fastbuild": config + "compilation_mode[fastbuild]",
        "asan": config + "sanitizer[address]",
        "lsan": config + "sanitizer[leak]",
        "tsan": config + "sanitizer[thread]",
        "ubsan": config + "sanitizer[undefined]",
        "no_sanitize": config + "sanitizer[none]",
        "exceptions": config + "exceptions[on]",
        "no_exceptions": config + "exceptions[off]",
        "rtti": config + "rtti[on]",
        "no_rtti": config + "rtti[off]",
        "full_lto": config + "lto[full]",
        "no_lto": config + "lto[none]",
        "coverage": config + "coverage[on]",
        "no_coverage": config + "coverage[off]",
    }
    defaults.update(backend_aliases(config))
    for name in TARGETS:
        if name in defaults or name in aliases:
            fail("SDK target conflicts with modifier alias: " + name)
        defaults[name] = sdk_modifiers(name)
    # Overrides can extend a built-in preset. New aliases see the replacements
    # regardless of the order in which the project declares them.
    builtins = struct(**defaults)
    overrides = {k: _expand(v, builtins) for k, v in aliases.items() if k in defaults}
    presets = struct(**(defaults | overrides))
    custom = {k: _expand(v, presets) for k, v in aliases.items() if k not in defaults}
    return struct(**(defaults | overrides | custom))

def cpp_config(aliases = {}, defaults = []):
    """Register a modifier constructor only in the consuming workspace."""
    # Buck2 also evaluates the PACKAGE of a library loaded as a source cell.
    # Only the workspace root can register a configuration constructor.
    if get_cell_name() != get_root_cell_name() or get_base_path():
        return
    presets = cpp_aliases(aliases)
    if defaults:
        # Package modifiers must contain fully qualified labels. Tag them at
        # the root so child packages and command-line modifiers can override them.
        modifiers = _expand(defaults, presets)
        location = ModifierPackageLocation(package_path = get_cell_name() + "//PACKAGE")
        groups = get_tagged_modifiers(modifiers, {}, location)
        set_modifiers([tagged_modifiers_to_json(group) for group in groups])

    native.set_cfg_constructor(
        stage0 = cfg_constructor_pre_constraint_analysis,
        stage1 = cfg_constructor_post_constraint_analysis,
        key = MODIFIER_METADATA_KEY,
        aliases = presets,
        extra_data = struct(),
    )

def cpp_constraints():
    """Declare shared configuration axes in the workspace's //buck/config package."""
    if TARGETS:
        native.constraint(name = "sdk", default = "_exec", values = ["_exec"] + list(TARGETS), visibility = ["PUBLIC"])
        for name in TARGETS:
            native.platform(name = "sdk-" + name, constraint_values = sdk_modifiers(name), visibility = ["PUBLIC"])
    native.configuration_alias(
        name = "default",
        actual = ":sdk-" + DEFAULT if TARGETS else "prelude//platforms:default",
        visibility = ["PUBLIC"],
    )
    for axis, choices in CONSTRAINTS.items():
        native.constraint(name = axis, default = choices[0], values = choices, visibility = ["PUBLIC"])

    native.constraint(
        name = "compilation_mode",
        default = "dbg",
        values = ["dbg", "opt", "fastbuild"],
        visibility = ["PUBLIC"],
    )

    native.constraint(
        name = "sanitizer",
        default = "none",
        values = ["none", "address", "thread", "undefined", "leak"] + (["memory"] if "runtime" in CONSTRAINTS else []),
        visibility = ["PUBLIC"],
    )

    native.constraint(name = "exceptions", default = "on", values = ["on", "off"], visibility = ["PUBLIC"])
    native.constraint(name = "rtti", default = "on", values = ["on", "off"], visibility = ["PUBLIC"])
    native.constraint(name = "coverage", default = "off", values = ["on", "off"], visibility = ["PUBLIC"])
