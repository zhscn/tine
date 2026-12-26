"""Bind each SDK selection to the CPU and OS seen by Prelude and third-party cells."""

def _read_targets():
    names = read_root_config("tine.sdk", "targets", "")
    if not names:
        return {}
    return {
        name: struct(
            triple = read_root_config("tine.sdk." + name, "triple"),
            linkage = read_root_config("tine.sdk." + name, "linkage"),
            cpu = read_root_config("tine.sdk." + name, "cpu_isa", ""),
            sysroot = bool(read_root_config("tine.sdk." + name, "sysroot_url")),
        )
        for name in names.split(",")
    }

TARGETS = _read_targets()
DEFAULT = read_root_config("tine.sdk", "default")
AXIS = get_root_cell_name() + "//buck/config:sdk"

def platform_constraints(triple):
    arch = triple.split("-")[0]
    cpu = "arm64" if arch == "aarch64" else arch
    return ["prelude//cpu/constraints:cpu[" + cpu + "]", "prelude//os/constraints:os[linux]"]

def sdk_modifiers(name):
    return [AXIS + "[" + name + "]"] + platform_constraints(TARGETS[name].triple)

def native_triple():
    return ("aarch64" if host_info().arch.is_aarch64 else "x86_64") + "-unknown-linux-gnu"

def _fallback():
    # Execution dependencies use the host CPU and carry no SDK constraint.
    native_targets = [k for k, t in TARGETS.items() if t.triple == native_triple()]
    return DEFAULT if DEFAULT in native_targets or not native_targets else native_targets[0]

_FALLBACK = _fallback()

def sdk_select(values):
    return select({AXIS + "[" + k + "]": v for k, v in values.items()} | {"DEFAULT": values[_FALLBACK]})
