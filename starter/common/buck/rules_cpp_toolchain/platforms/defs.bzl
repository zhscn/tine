"""Opt-in REAPI cache and worker platforms for the host toolchain."""

load("@prelude//cfg/exec_platform:marker.bzl", "get_exec_platform_marker")

def _impl(ctx):
    platform = ExecutionPlatformInfo(
        label = ctx.label.raw_target(),
        configuration = ctx.attrs.host[PlatformInfo].configuration,
        executor_config = CommandExecutorConfig(
            local_enabled = True,
            use_limited_hybrid = True,
            remote_enabled = ctx.attrs.execute_remotely,
            allow_cache_uploads = not ctx.attrs.execute_remotely,
            remote_cache_enabled = True,
            remote_execution_properties = ctx.attrs.properties,
            remote_execution_use_case = "buck2-default",
            remote_output_paths = "output_paths",
        ),
    )
    return [
        DefaultInfo(),
        ExecutionPlatformRegistrationInfo(
            platforms = [platform],
            exec_marker_constraint = get_exec_platform_marker(),
        ),
    ]

remote_platform = rule(
    impl = _impl,
    attrs = {
        "execute_remotely": attrs.bool(default = True),
        "host": attrs.dep(default = "prelude//platforms:default"),
        "properties": attrs.dict(attrs.string(), attrs.string()),
    },
)
