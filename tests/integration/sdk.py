"""Test the published component contract, including local and worker builds."""

import os
import subprocess
import sys
import unittest
from pathlib import Path

import remote

LLVM = """
[toolchain]
compiler = "clang@23.1.8-1"
runtime = "libcxx@23.1.8-1"
"""


class SDK(remote.Remote):
    def test_linux_targets(self):
        self.replace("app/main.cc", "import math;", "import math;\nimport std.compat;")
        # Keep the daemon and output tree when changing targets and linkages.
        for triple, root in (
            ("x86_64-unknown-linux-gnu", "el7@2.17.0-1"),
            ("aarch64-unknown-linux-gnu", "el8@2.28.0-1"),
            ("aarch64-unknown-linux-musl", "musl@1.2.5-1"),
            ("x86_64-unknown-linux-musl", "musl@1.2.5-1"),
        ):
            for mode in ("static", "shared"):
                with self.subTest(target=triple, linkage=mode):
                    self.write(
                        "tine.toml",
                        LLVM + f'target="{triple}"\nsysroot="{root}"\nlinkage="{mode}"',
                    )
                    subprocess.run(["tine", "sync"], cwd=self.work, check=True)
                    exe = self.output("//app:app")
                    self.run_target(exe, triple, mode)

    def run_target(self, exe, target, mode):
        sysroot = self.output("toolchains//:sdk_sysroot")
        lib = self.output("toolchains//:sdk_runtime") / "lib" / target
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
            self.write("tine.toml", LLVM + 'sysroot = "el7@2.17.0-1"')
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
