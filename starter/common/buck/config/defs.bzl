"""The project's inline test policy is independent of its compiler presets."""

load("@tine//config:defs.bzl", _cpp_config = "cpp_config")

def set_inline_tests(enabled):
    """Override the inherited inline test policy for this package tree."""
    write_package_value("cpp.inline_tests", enabled, overwrite = True)

def cpp_config(aliases = {}, defaults = [], inline_tests = True):
    set_inline_tests(inline_tests and get_cell_name() == get_root_cell_name())
    _cpp_config(aliases = aliases, defaults = defaults)
