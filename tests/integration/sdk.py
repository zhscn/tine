"""Test the published component contract, including local and worker builds."""

import json
import os
import subprocess
import sys
import unittest
from pathlib import Path
from unittest.mock import patch

import remote

LLVM = """
[toolchain]
compiler = "clang@23.1.8-1"
runtime = "libcxx@23.1.8-2"
"""


class SDK(remote.Remote):
    def test_linux_targets(self):
        # The CLI and the test harness must reuse the same Buck2 daemon.
        self.enterContext(patch.dict(os.environ, BUCK2=str(self.buck)))
        self.replace("app/main.cc", "import math;", "import math;\nimport std.compat;")
        self.replace(
            "app/BUCK",
            '    name = "app",',
            """
            name = "app",
            preprocessor_flags = select({
                "prelude//cpu:arm64": ["-DEXPECT_ARM=1"],
                "prelude//cpu:x86_64": ["-DEXPECT_ARM=0"],
            }),""",
        )
        self.replace(
            "app/main.cc",
            "int main()",
            """
            #if EXPECT_ARM != defined(__aarch64__)
            #error Buck2 and Clang selected different CPUs
            #endif
            int main()""",
        )
        profiles = {}
        data = LLVM + 'default = "arm64"\n'
        for name, triple, root in (
            ("x86_64", "x86_64-unknown-linux-gnu", "el7@2026.12.1-1"),
            ("arm64", "aarch64-unknown-linux-gnu", "el8@2026.12.1-1"),
            ("arm_musl", "aarch64-unknown-linux-musl", "musl@2026.12.1-1"),
            ("x86_musl", "x86_64-unknown-linux-musl", "musl@2026.12.1-1"),
        ):
            for mode in ("static", "shared"):
                key = name if mode == "static" else name + "_shared"
                profiles[key] = triple, mode
                data += f'[toolchain.targets.{key}]\ntriple="{triple}"\nsysroot="{root}"\nlinkage="{mode}"\n'
        self.write("tine.toml", data)
        subprocess.run(["tine", "sync"], cwd=self.work, check=True)
        lock = (self.work / "tine.lock").read_bytes()
        for args, strategy, roles in (
            ([], "prebuilt", {"compiler", "sysroot", "runtime"}),
            (
                ["-m", "build_runtime"],
                "source",
                {"compiler", "sysroot", "runtime_source"},
            ),
            (
                ["-m", "release", "-m", "msan"],
                "msan",
                {"compiler", "sysroot", "runtime", "runtime_source"},
            ),
        ):
            result = json.loads(
                subprocess.check_output(
                    ["tine", "explain", "//app:app", "--json", "-m", "x86_64", *args],
                    cwd=self.work,
                )
            )
            self.assertEqual(result["runtime"]["strategy"], strategy)
            self.assertEqual(result["runtime"]["profile"], "x86_64")
            self.assertEqual({p["role"] for p in result["inputs"]}, roles)
            for pin in result["inputs"]:
                self.assertIn(pin["manifest_sha256"].encode(), lock)
                self.assertIn(pin["artifact_sha256"].encode(), lock)
            abi = next(p["abi"] for p in result["inputs"] if p["role"] == "sysroot")
            self.assertEqual(abi["libc_version"], "2.17")
            self.assertEqual(abi["cpu_isa"], "x86-64")
            self.assertEqual(result["runtime"]["cpu_isa"], abi["cpu_isa"])
            self.assertTrue(abi["linux_uapi"])
            if strategy == "msan":
                self.assertIn("sdk_runtime", result["seed"])
                self.assertIn("root//buck/config:lto", result["removed"])
                self.assertIn("root//buck/config:sdk", result["projected"])
        self.buck2(
            "build",
            "//app:app",
            "-m",
            "x86_musl",
            "-m",
            "msan",
            error="MSan requires a glibc sysroot",
        )
        # A C++ generator must execute on the host even with an ARM default.
        self.write(
            "gen/BUCK",
            """
            cxx_binary(name="tool", srcs=["tool.cc"])
            genrule(name="check", out="check", cmd="$(exe :tool) > $OUT")
        """,
        )
        self.write(
            "gen/tool.cc",
            """
            #ifndef __x86_64__
            #error Unexpected execution platform
            #endif
            #include <cstdio>
            int main() { std::puts("host"); }
        """,
        )
        self.assertEqual(self.output("//gen:check").read_text().strip(), "host")
        self.buck2("build", "//app:app?arm64", "//app:app?x86_64")
        initial = self.output("//app:app")
        self.run_target(initial, *profiles["arm64"])
        for key, (triple, mode) in profiles.items():
            with self.subTest(target=triple, linkage=mode):
                exe = self.output("//app:app", "-m", key)
                self.run_target(exe, triple, mode, "-m", key)
                report = json.loads(
                    subprocess.check_output(
                        ["tine", "audit", "//app:app", "--json", "-m", key],
                        cwd=self.work,
                    )
                )
                self.assertTrue(report["ok"])
                self.assertEqual(report["target"], triple)
                self.assertEqual(Path(report["images"][0]["path"]), exe.resolve())
                self.assertEqual(
                    report["abi"]["libc"], "musl" if triple.endswith("-musl") else "glibc"
                )
        self.assertEqual(initial, self.output("//app:app"))
        self.assertEqual(self.actions(), [])
        self.assertEqual(lock, (self.work / "tine.lock").read_bytes())
        self.run_target(
            self.output(
                "//app:app", "--target-platforms", "root//buck/config:sdk-x86_64"
            ),
            *profiles["x86_64"],
            "-m",
            "x86_64",
        )

    def run_target(self, exe, target, mode, *flags):
        sysroot = self.output("toolchains//:sdk_sysroot", *flags)
        lib = self.output("toolchains//:sdk_runtime", *flags) / "lib" / target
        dynamic = subprocess.check_output(["readelf", "-d", exe], text=True)
        self.assertEqual("libc++.so.1" in dynamic, mode == "shared")
        musl = target.endswith("-musl")
        if musl and mode == "static":
            self.assertNotIn("NEEDED", dynamic)
        if target.startswith("aarch64"):
            paths = f"{lib}:{sysroot}/lib64:{sysroot}/usr/lib64:{sysroot}/usr/lib"
            subprocess.run(
                ["qemu-aarch64", "-L", sysroot, "-E", f"LD_LIBRARY_PATH={paths}", exe],
                check=True,
            )
        elif musl and mode == "shared":
            subprocess.run(
                [sysroot / "usr/lib/libc.so", "--library-path", lib, exe], check=True
            )
        else:
            subprocess.run(
                [exe], env=dict(os.environ, LD_LIBRARY_PATH=str(lib)), check=True
            )

    def test_managed_runtime(self):
        self.start_worker()
        lock = None
        for mode, image, expected in (
            ("@cache", "local", "Local"),
            ("@cache", "local", "Cache"),
            ("@remote", "worker", "Re"),
        ):
            if lock:
                self.use_starter()
                self.write("tine.lock", lock)
            self.write("tine.toml", LLVM + 'sysroot = "el7@2026.12.1-1"')
            self.replace(
                "buck/toolchains/BUCK",
                "cpp_toolchains()",
                f'cpp_toolchains(runtime_environment="{image}")',
            )
            self.replace(
                "app/main.cc", "import math;", "import math;\nimport std.compat;"
            )
            if not lock:
                subprocess.run(["tine", "lock"], check=True, cwd=self.work)
                lock = (self.work / "tine.lock").read_text()
            subprocess.run(
                ["tine", "sync", "--locked", "--offline"], check=True, cwd=self.work
            )
            actions = self.executors("build", mode, "//app:app", "-m", "msan")
            self.assertEqual(actions.get("llvm_runtime"), {expected}, actions)
            self.assert_program("//app:app", 0, mode, "-m", "msan")
            if expected == "Local":
                with (self.work / "buck/config/BUCK").open("a") as config:
                    config.write(
                        '\nconstraint(name="app_mode", values=["a","b"], default="a", visibility=["PUBLIC"])\n'
                    )
                for variant in (
                    "debug",
                    "release",
                    "no_rtti",
                    "thin_lto",
                    "llvm_runtime",
                    "root//buck/config:app_mode[a]",
                    "root//buck/config:app_mode[b]",
                ):
                    actions = self.executors(
                        "build",
                        mode,
                        "toolchains//:runtime",
                        "-m",
                        "msan",
                        "-m",
                        variant,
                    )
                    self.assertNotIn("llvm_runtime", actions, (variant, actions))

        # Materialize the same pins for the local directory input tests.
        env = os.environ.copy()
        for key, label in (
            ("LLVM_PREFIX", "compiler"),
            ("TINE_SYSROOT", "sysroot"),
            ("TINE_RUNTIME_PREFIX", "runtime"),
            ("TINE_RUNTIME_SOURCES", "sources"),
        ):
            env[key] = str(self.output("toolchains//:sdk_" + label).resolve())
        subprocess.run(
            [
                sys.executable,
                Path(__file__).with_name("integration.py"),
                "Project.test_source_runtime",
            ],
            env=env,
            check=True,
        )


if __name__ == "__main__":
    unittest.main(
        defaultTest=["SDK.test_linux_targets", "SDK.test_managed_runtime"],
        verbosity=2,
    )
