"""Test project-declared SDK archives on Linux, locally and on a loopback worker."""

import json
import os
import shutil
import subprocess
import unittest
from pathlib import Path
from unittest.mock import patch

import remote

ARCHIVES = Path(os.environ["TINE_SDK_ARCHIVES"]).resolve()


class SDK(remote.Remote):
    def configure(self, archives, **options):
        root = self.work / "buck/toolchains"
        lines = ['load("@rules_cpp_toolchain//toolchains:defs.bzl", "cpp_toolchains")']
        for name in dict.fromkeys(["clang", "source", *archives]):
            archive = name + ".tar.zst"
            shutil.copyfile(ARCHIVES / archive, root / archive)
            lines.append(f'extract_archive(name="{name}", src="{archive}")')
        args = dict(
            distribution=":clang",
            runtime_sources=":source",
            runtime_jobs=int(os.environ.get("TINE_RUNTIME_JOBS", "4")),
            **options,
        )
        lines.append(
            "cpp_toolchains(" + ", ".join(f"{k}={v!r}" for k, v in args.items()) + ")"
        )
        self.write("buck/toolchains/BUCK", "\n".join(lines))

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
            }) + select({
                "root//buck/config:sdk[x86_64]": ["-DEXPECT_GLIBC_MINOR=17"],
                "root//buck/config:sdk[x86_64_shared]": ["-DEXPECT_GLIBC_MINOR=17"],
                "root//buck/config:sdk[x86_el8]": ["-DEXPECT_GLIBC_MINOR=28"],
                "root//buck/config:sdk[x86_el8_shared]": ["-DEXPECT_GLIBC_MINOR=28"],
                "DEFAULT": [],
            }),""",
        )
        self.replace(
            "app/main.cc",
            "int main()",
            """
            #if EXPECT_ARM != defined(__aarch64__)
            #error Buck2 and Clang selected different CPUs
            #endif
            #ifdef EXPECT_GLIBC_MINOR
            #include <gnu/libc-version.h>
            #include <features.h>
            static_assert(__GLIBC__ == 2 && __GLIBC_MINOR__ == EXPECT_GLIBC_MINOR);
            #endif
            int main()""",
        )
        self.replace(
            "app/main.cc",
            "return square(4)",
            """
            #ifdef EXPECT_GLIBC_MINOR
            if (std::string_view(gnu_get_libc_version()) !=
                "2." + std::to_string(EXPECT_GLIBC_MINOR)) return 2;
            #endif
            return square(4)""",
        )
        profiles = {}
        targets = {}
        archives = []
        for name, triple, root in (
            ("arm64", "aarch64-unknown-linux-gnu", "el8"),
            ("x86_64", "x86_64-unknown-linux-gnu", "el7"),
            ("x86_el8", "x86_64-unknown-linux-gnu", "el8"),
            ("arm_musl", "aarch64-unknown-linux-musl", "musl"),
            ("x86_musl", "x86_64-unknown-linux-musl", "musl"),
        ):
            sdk = root + "-" + triple
            libcxx = "libcxx-" + triple
            archives.extend([sdk, libcxx])
            for mode in ("static", "shared"):
                key = name if mode == "static" else name + "_shared"
                profiles[key] = triple, mode, ARCHIVES / (sdk + ".json")
                targets[key] = (
                    f'struct(triple="{triple}", sysroot=":{sdk}", runtime=":{libcxx}", linkage="{mode}")'
                )
        self.configure(archives)
        self.write(
            "buck/rules_cpp_toolchain/config/targets.bzl",
            "TARGETS = {" + ", ".join(f'"{k}": {v}' for k, v in targets.items()) + "}",
        )
        for args, strategy in (
            ([], "prebuilt"),
            (["-m", "build_runtime"], "source"),
            (["-m", "release", "-m", "msan"], "msan"),
        ):
            result = json.loads(
                subprocess.check_output(
                    ["tine", "explain", "//app:app", "--json", "-m", "x86_64", *args],
                    cwd=self.work,
                )
            )
            self.assertEqual(result["runtime"]["strategy"], strategy)
            self.assertEqual(result["runtime"]["profile"], "x86_64")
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
        self.run_target(initial, *profiles["arm64"][:2])
        for key, (triple, mode, abi) in profiles.items():
            with self.subTest(profile=key, target=triple, linkage=mode):
                exe = self.output("//app:app", "-m", key)
                self.run_target(exe, triple, mode, "-m", key)
                report = json.loads(
                    subprocess.check_output(
                        [
                            "tine",
                            "audit",
                            "//app:app",
                            "--abi-file",
                            abi,
                            "--json",
                            "-m",
                            key,
                        ],
                        cwd=self.work,
                    )
                )
                self.assertTrue(report["ok"])
                self.assertEqual(report["target"], triple)
                self.assertEqual(Path(report["images"][0]["path"]), exe.resolve())
                self.assertEqual(
                    report["abi"]["libc"],
                    "musl" if triple.endswith("-musl") else "glibc",
                )
        self.assertEqual(initial, self.output("//app:app"))
        self.assertEqual(self.actions(), [])
        self.run_target(
            self.output(
                "//app:app", "--target-platforms", "root//buck/config:sdk-x86_64"
            ),
            *profiles["x86_64"][:2],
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
        elif not musl:
            loader = sysroot / "lib64/ld-linux-x86-64.so.2"
            paths = f"{lib}:{sysroot}/lib64:{sysroot}/usr/lib64"
            subprocess.run([loader, "--library-path", paths, exe], check=True)
        elif mode == "shared":
            subprocess.run(
                [sysroot / "usr/lib/libc.so", "--library-path", lib, exe], check=True
            )
        else:
            subprocess.run([exe], check=True)

    def test_runtime_cache(self):
        self.start_worker()
        triple = "x86_64-unknown-linux-gnu"
        for mode, image, expected in (
            ("@buck/cache", "local", "Local"),
            ("@buck/cache", "local", "Cache"),
            ("@buck/remote", "worker", "Re"),
        ):
            if expected != "Local":
                self.use_starter()
            self.configure(
                ["el7-" + triple, "libcxx-" + triple],
                target_triple=triple,
                sysroot=":el7-" + triple,
                runtime_prefix=":libcxx-" + triple,
                runtime_environment=image,
            )
            self.replace(
                "app/main.cc", "import math;", "import math;\nimport std.compat;"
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


if __name__ == "__main__":
    unittest.main(
        defaultTest=["SDK.test_linux_targets", "SDK.test_runtime_cache"],
        verbosity=2,
    )
