"""Prove cross-workspace REAPI hits for both standard modules and a fmt module."""

import argparse
import hashlib
import json
import os
import secrets
import shutil
import subprocess
import tarfile
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
SHARED = {
    ("rules_cppm//:std", "cpp_std"),
    ("rules_cppm//:std.compat", "cpp_std"),
    ("fmt//module:fmt", "cpp_scan"),
    ("fmt//module:fmt", "cpp_compile"),
    ("fmt//module:fmt", "archive"),
}


def local_port(base, name, rules):
    # Use ordinary registry entries for both build-time dependencies.
    # Keep checkout paths, permissions and timestamps out of the tarball.
    archive = base / "registry" / (name + ".tar")
    with tarfile.open(archive, "w") as tar:
        for file in sorted(rules.rglob("*")):
            if not file.is_file() or "__pycache__" in file.parts:
                continue
            entry = tarfile.TarInfo(file.relative_to(rules).as_posix())
            entry.size = file.stat().st_size
            with file.open("rb") as stream:
                tar.addfile(entry, stream)
    release = {
        "name": name,
        "version": "local",
        "revision": 1,
        "source": {
            "url": archive.name,
            "sha256": hashlib.sha256(archive.read_bytes()).hexdigest(),
        },
    }
    port = base / "ports" / name
    port.mkdir()
    (port / "release.json").write_text(json.dumps(release))


def checkout(base, name, args, nonce):
    project = base / name
    shutil.copytree(ROOT / "examples/workspace", project)
    (project / ".buckconfig.local").write_text(
        f"[tine]\ncompiler = {args.compiler}\n"
        f"[rules_cppm]\nllvm_prefix = {args.llvm_prefix}\ngcc_prefix = {args.gcc_prefix}\n"
        f"[buck2_re_client]\naddress = {args.address}\ntls = false\n"
    )
    # A fresh flag forces cold compiler actions. Identical object bytes can
    # still reuse earlier archive and link actions.
    (project / "buck/toolchains/BUCK").write_text(
        'load("@tine//toolchains:defs.bzl", "cpp_toolchains")\n\n'
        f'cpp_toolchains(cxx_flags = ["-DTINE_PROBE_{nonce}"])\n'
    )
    app = project / name
    app.mkdir()
    (app / "BUCK").write_text(
        'load("@rules_cppm//:defs.bzl", "cxx_module_binary")\n\n'
        'cxx_module_binary(name = "client", srcs = ["client.cc"], deps = ["fmt//module:fmt"])\n'
    )
    (app / "client.cc").write_text(
        "import std;\nimport std.compat;\nimport fmt;\n"
        "int main() {\n"
        f'  std::string text = fmt::format("{name}={{}}", 42);\n'
        '  fmt::print("{}\\n", text);\n'
        "}\n"
    )
    subprocess.run(
        [args.tine, "sync", "--registry", base / "registry"], cwd=project, check=True
    )
    return project


def build(work, args, modifiers):
    def buck(*argv):
        return subprocess.check_output(
            [args.buck2, *argv], cwd=work, text=True, timeout=240
        )

    flags = [opt for name in modifiers for opt in ("-m", name)]
    target = f"//{work.name}:client"
    output = buck("build", "@" + args.mode, target, "--show-output", *flags)
    events = buck("log", "what-ran", "--format", "json")
    binary = work / output.strip().split(maxsplit=1)[1]
    value = subprocess.check_output([binary], text=True, timeout=30).strip()
    if value != f"{work.name}=42":
        raise AssertionError(value)
    actions = {}
    for line in events.splitlines():
        event = json.loads(line)
        identity = event["identity"]
        key = (identity.split()[0], identity.rsplit("(", 1)[1].split()[0].rstrip(")"))
        record = event["reproducer"]
        actions[key] = (record["executor"], record["details"].get("digest"))
    return actions


def verify(projects, args):
    modes = [("debug",), ("debug", "asan"), ("release",)]
    if args.compiler == "clang":
        modes.append(("debug", "hardening_fast"))
    producer, consumer = projects
    hidden = producer.with_name("hidden")
    executor_kind = "Local" if args.mode == "cache" else "Re"
    seen = set()
    for mode in modes:
        first = build(producer, args, mode)
        # A consumer must be able to import the BMIs after the producer vanishes.
        producer.rename(hidden)
        try:
            second = build(consumer, args, mode)
        finally:
            hidden.rename(producer)
        for key in sorted(SHARED):
            executor, produced = first[key]
            hit, digest = second[key]
            expected = (
                {executor_kind, "Cache"} if key[1] == "archive" else {executor_kind}
            )
            if (
                executor not in expected
                or not digest
                or (key[1] != "archive" and digest in seen)
                or hit != "Cache"
                or (produced and produced != digest)
            ):
                raise AssertionError((mode, key, first[key], second[key]))
            seen.add(digest)
        for project, actions in zip(projects, (first, second)):
            for category in ("cpp_scan", "cpp_compile", "cxx_link_executable"):
                key = (f"root//{project.name}:client", category)
                expected = (
                    {executor_kind, "Cache"}
                    if category == "cxx_link_executable"
                    else {executor_kind}
                )
                if actions[key][0] not in expected:
                    raise AssertionError((key, actions[key]))
        print(
            args.compiler,
            mode,
            "shared",
            len(SHARED),
            "cache hits",
            {
                key[0]: second[key][1][:12]
                for key in SHARED
                if key[1] in ("cpp_std", "cpp_compile")
            },
            flush=True,
        )
    for project in projects:
        if actions := build(project, args, modes[0]):
            raise AssertionError(("unexpected work on return to Debug", actions))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--mode", choices=("cache", "remote"), default="cache")
    parser.add_argument("--compiler", choices=("clang", "gcc"), default="clang")
    parser.add_argument(
        "--rules-cppm", type=Path, required=True, help="rules_cppm checkout"
    )
    parser.add_argument("--tine", default=ROOT / "tine", type=Path)
    parser.add_argument("--buck2", default=ROOT / "starter/common/buck2", type=Path)
    parser.add_argument("--address", default="grpc://127.0.0.1:50051")
    parser.add_argument("--llvm-prefix", default=os.getenv("LLVM_PREFIX", "/usr"))
    parser.add_argument("--gcc-prefix", default="/usr")
    args = parser.parse_args()
    if not args.buck2.is_file() or not (args.rules_cppm / "rules/defs.bzl").is_file():
        parser.error("provide a Buck2 launcher and a rules_cppm checkout")
    args.buck2 = args.buck2.resolve()
    args.tine = args.tine.resolve()
    with tempfile.TemporaryDirectory(prefix="tine-cache-") as tmp:
        base = Path(tmp)
        shutil.copytree(ROOT / "examples/ports", base / "ports")
        (base / "registry").mkdir()
        local_port(base, "tine", ROOT / "rules")
        local_port(base, "rules_cppm", args.rules_cppm / "rules")
        subprocess.run(
            [args.tine, "registry", "build", base / "ports", base / "registry"],
            check=True,
        )
        nonce = secrets.token_hex(8)
        projects = [checkout(base, name, args, nonce) for name in ("alpha", "beta")]
        try:
            verify(projects, args)
        finally:
            for project in projects:
                subprocess.run(
                    [args.buck2, "kill"], check=False, cwd=project, capture_output=True
                )


if __name__ == "__main__":
    main()
