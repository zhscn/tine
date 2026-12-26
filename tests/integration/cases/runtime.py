"""Check the selected libc++ through the driver, module files and MSan."""

import json
import os
import platform
import shutil
import subprocess
import unittest
from pathlib import Path


class Runtime:
    def test_sdk_projection(self):
        self.write(
            "buck/rules_cpp_toolchain/config/targets.bzl",
            """
            TARGETS = {
                "arm": struct(triple="aarch64-unknown-linux-gnu", sysroot=":el8", runtime=":arm_runtime", cpu="armv8-a"),
                "host": struct(triple="x86_64-unknown-linux-gnu", sysroot=":el7", runtime=":host_runtime", linkage="shared"),
                "native": struct(triple="x86_64-unknown-linux-gnu", sysroot=None, runtime=":host_runtime"),
            }
            """,
        )
        archives = ("clang", "source", "arm_runtime", "el8", "host_runtime", "el7")
        self.write(
            "buck/toolchains/BUCK",
            "\n".join(
                [
                    'load("@rules_cpp_toolchain//toolchains:defs.bzl", "cpp_toolchains")',
                    *(
                        f'http_archive(name="{name}", urls=["https://invalid.example/{name}.tar.zst"], sha256="{i}" * 64)'
                        for i, name in enumerate(archives, 1)
                    ),
                    'cpp_toolchains(distribution=":clang", runtime_sources=":source")',
                ]
            ),
        )
        self.replace(".buckconfig", "[cells]", "[cells]\nvendor_lib = vendor/lib")
        self.replace(
            ".buckconfig",
            "target_platform_detector_spec = ",
            "target_platform_detector_spec = target:vendor_lib//...->//buck/config:default ",
        )
        self.write(
            "platform/BUCK",
            """
            genrule(name="cpu", out="cpu", cmd=select({
                "prelude//cpu:arm64": "echo arm > $OUT",
                "prelude//cpu:x86_64": "echo x86 > $OUT",
            }))
        """,
        )
        self.write("vendor/lib/BUCK", (self.work / "platform/BUCK").read_text())
        for flags, cpu in (
            ((), "arm"),
            (("-m", "host"), "x86"),
            (("-m", "arm"), "arm"),
            (("--target-platforms", "root//buck/config:sdk-native"), "x86"),
        ):
            for label in ("//platform:cpu", "vendor_lib//:cpu"):
                self.assertEqual(self.output(label, *flags).read_text().strip(), cpu)

        def graph(*modifiers):
            outputs = json.loads(
                self.buck2(
                    "aquery",
                    'deps("toolchains//:runtime")',
                    "--json",
                    "--output-attribute",
                    "category",
                    *(flag for m in modifiers for flag in ("-m", m)),
                )
            )
            builds = [
                k for k, v in outputs.items() if v.get("category") == "llvm_runtime"
            ]
            self.assertEqual(len(builds), 1, outputs)
            downloads = sorted(
                k for k, v in outputs.items() if v.get("category") == "download_file"
            )
            return builds[0], downloads

        # A new workspace axis must be classified as application or SDK policy.
        constraints = json.loads(
            self.buck2(
                "targets",
                "//buck/config:",
                "--json",
                "--output-attribute",
                "buck.type|name|default",
            )
        )
        defaults = [
            "root//buck/config:{}[{}]".format(x["name"], x["default"])
            for x in constraints
            if x["buck.type"].endswith(":constraint")
            and x["name"] not in ("sdk", "runtime", "sanitizer")
        ]
        self.assertIn("root//buck/config:stdlib[libc++]", defaults)
        for mode, count in (("msan", 4), ("build_runtime", 3)):
            base = graph(mode)
            self.assertEqual(len(base[1]), count)
            self.assertEqual(graph(mode, *defaults), base)
            for variant in (
                "debug",
                "release",
                "no_rtti",
                "no_exceptions",
                "thin_lto",
                "full_lto",
                "llvm_runtime",
                "libunwind",
                "coverage",
                "split_dwarf",
                "experimental_non_cascading",
            ):
                with self.subTest(mode=mode, variant=variant):
                    self.assertEqual(graph(mode, variant), base)
            self.assertNotEqual(graph(mode, "host"), base)
        self.buck2(
            "build",
            "//app:app",
            "-m",
            "native",
            "-m",
            "msan",
            error="requires runtime_sources",
        )
        self.buck2(
            "build",
            "//app:app",
            "-m",
            "arm",
            "-m",
            "prelude//cpu/constraints:cpu[x86_64]",
            error="incompatible",
        )

    def test_explain_local_runtime(self):
        self.replace(
            "buck/toolchains/BUCK", "cpp_toolchains()", 'cpp_toolchains(standard="20")'
        )
        output = subprocess.check_output(
            ["tine", "explain", "//app:app", "--json", "-m", "debug"], cwd=self.work
        )
        report = json.loads(output)
        self.assertEqual(report["runtime"]["strategy"], "system")
        self.assertEqual(report["runtime"]["standard"], "20")
        self.assertEqual(report["settings"]["compilation_mode"], "debug")
        self.assertEqual(report["settings"]["stdlib"], "libc++")
        self.assertEqual(report["settings"]["linker"], "lld")
        self.assertEqual(report["runtime"]["unwindlib"], "libgcc")
        self.assertNotIn("inputs", report)
        self.assertNotIn("projected", report)

    @unittest.skipUnless(platform.system() == "Linux", "Linux runtime builds")
    def test_runtime_requires_inputs(self):
        for modifier in ("msan", "build_runtime"):
            self.buck2(
                "build",
                "//app:app",
                "-m",
                modifier,
                error="requires runtime_sources, target_triple and sysroot",
            )

        self.replace(
            "buck/toolchains/BUCK",
            "cpp_toolchains()",
            'cpp_toolchains(runtime_environment="ci-image")',
        )
        self.buck2("build", "//app:app", error="requires artifact inputs")

    @unittest.skipUnless(
        os.getenv("TINE_RUNTIME_SOURCES"), "needs the clangup Linux SDK"
    )
    def test_source_runtime(self):
        triple = platform.machine() + "-unknown-linux-gnu"
        seed = Path(os.environ["TINE_RUNTIME_PREFIX"])
        src = Path(os.environ["TINE_RUNTIME_SOURCES"])
        if src.is_file():
            shutil.copyfile(src, self.work / "buck/toolchains/source.tar.zst")
            src = "source.tar.zst"
        with (self.work / ".buckconfig.local").open("a") as settings:
            settings.write(f"\n[sdk]\nsources = {src}\n")
        self.replace(
            "buck/toolchains/BUCK",
            "cpp_toolchains()",
            f'''cpp_toolchains(
                target_triple = "{triple}",
                sysroot = "{os.environ["TINE_SYSROOT"]}",
                runtime_prefix = "{seed}",
                runtime_sources = read_root_config("sdk", "sources"),
                runtime_jobs = {int(os.environ.get("TINE_RUNTIME_JOBS", "4"))},
                cxx_flags = ["-B{seed}/lib/{triple}"],
            )''',
        )
        for option in ("system_runtime", "unwind_libgcc"):
            self.buck2(
                "build", "//app:app", "-m", "msan", "-m", option, error="incompatible"
            )
        self.write(
            "probe/BUCK",
            """
            load("@rules_cppm//:defs.bzl", "cxx_module_binary")
            cxx_module_binary(name="app", srcs=["main.cc"])
            cxx_binary(name="shadow", srcs=["shadow.cc"])
            """,
        )
        self.write(
            "probe/main.cc",
            """
            import std;
            import std.compat;
            int main(int argc, char**) {
                auto n = std::make_unique_for_overwrite<int>();
                if (argc == 1) *n = -42;
                return std::format("{}", ::abs(*n)) != "42";
            }
            """,
        )
        self.write(
            "probe/shadow.cc",
            """
            #include <charconv>
            #include <sanitizer/msan_interface.h>
            int main(int argc, char**) {
                char buf[128];
                __msan_poison(buf, sizeof(buf));
                auto r = std::to_chars(buf, buf + sizeof(buf), 123.45 * argc,
                                       std::chars_format::fixed, 5);
                return r.ec != std::errc() || __msan_test_shadow(buf, r.ptr - buf) != -1;
            }
            """,
        )
        msan = ("-m", "msan")
        paths = set()
        for flags in ((), msan, ("-m", "build_runtime")):
            exe = self.output("//probe:app", *flags)
            log = self.buck2("log", "what-ran")
            self.assertEqual(log.count("(llvm_runtime)"), int(bool(flags)), log[-1000:])
            subprocess.run([exe], check=True)
            if flags == msan:
                result = subprocess.run(
                    [exe, "uninitialized"],
                    check=False,
                    capture_output=True,
                    text=True,
                    env=dict(os.environ, MSAN_OPTIONS="exitcode=86"),
                )
                self.assertEqual(result.returncode, 86, result.stderr)
                self.assertIn("use-of-uninitialized-value", result.stderr)
            root = self.output("toolchains//:runtime", *flags) if flags else seed
            self.check_std_inputs(root, triple, flags, paths)
        self.assertEqual(len(paths), 6)
        self.assert_program("//probe:shadow", 0, *msan)
        self.assert_program("//probe:app", 0, *msan, "-m", "release")
        self.assertNotIn("(llvm_runtime)", self.buck2("log", "what-ran"))

        entries = self.read("//probe:app[compilation-database]", *msan)
        args = self.arguments(entries[0])
        self.assertIn("-g", args)
        self.assertNotIn("-gline-tables-only", args)
        self.assertNotIn("-fPIE", args)
        self.write(
            "buck/toolchains/BUCK",
            f'''load("@rules_cpp_toolchain//toolchains:defs.bzl", "cpp_toolchains")
cpp_toolchains(runtime_prefix="{seed}", runtime_linkage="shared")
''',
        )
        exe = self.output("//probe:app")
        needed = subprocess.check_output(["readelf", "-d", exe], text=True)
        self.assertIn("libc++.so.1", needed)
        subprocess.run(
            [exe],
            check=True,
            env=dict(os.environ, LD_LIBRARY_PATH=str(seed / "lib" / triple)),
        )

    def check_std_inputs(self, root, triple, flags, paths):
        clang = Path(self.prefix) / "bin/clang"
        base = []
        for name in ("std", "std.compat"):
            pcm = self.output("rules_cppm//:" + name, *flags)
            paths.add(pcm)
            info = subprocess.check_output(
                [clang, "-module-file-info", *base, pcm], cwd=self.work, text=True
            )
            files = {
                Path(line.split("Input file: ", 1)[1].split(" [")[0]).resolve()
                for line in info.splitlines()
                if "Input file: " in line
            }
            self.assertIn(root.resolve() / f"share/libc++/v1/{name}.cppm", files)
            if name == "std":
                self.assertIn(
                    root.resolve() / f"include/{triple}/c++/v1/__config_site", files
                )
                base = [f"-fmodule-file=std={pcm}"]
