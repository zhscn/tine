"""Materialize the Linux SDK test inputs from a clangup distribution plan."""

import hashlib
import json
import os
import subprocess
import sys
from pathlib import Path

BASE = "https://dl.clangup.dev/releases"
HOST = "x86_64-unknown-linux-gnu"


def download(url, dest, expected=None):
    subprocess.run(
        ["curl", "-fsSL", "--retry", "3", "-o", dest, url],
        check=True,
    )
    if expected:
        with dest.open("rb") as stream:
            digest = hashlib.file_digest(stream, "sha256").hexdigest()
        if digest != expected["sha256"] or dest.stat().st_size != expected["size"]:
            raise ValueError(f"Invalid size or SHA-256 for {url}")


def fetch(plan, directory):
    directory.mkdir(parents=True, exist_ok=True)
    releases = {}
    for spec in plan:
        pin = spec["release"]
        name = pin["component"]
        target = spec["runtime_requirements"]["triple"]
        if target != "source" and "-linux-" not in target:
            continue
        if name == "gcc" or (name == "clang" and target != HOST):
            continue
        base = f"{BASE}/{name}/{pin['version']}-{pin['release']}"
        if base not in releases:
            path = directory / f"{name}-release.json"
            download(f"{base}/release.json", path)
            record = json.loads(path.read_text())
            if record["schema"] != "clangup.release/v2" or record["release"] != pin:
                raise ValueError(f"Unexpected release record for {base}")
            releases[base] = {a["target"]: a for a in record["artifacts"]}
        entry = releases[base][target]
        url = f"{base}/targets/{target}"
        stem = f"{name}-{target}"
        if name == "clang" or target == "source":
            stem = "clang" if name == "clang" else "source"
        manifest = directory / f"{stem}.manifest.json"
        download(f"{url}/manifest.json", manifest, entry["manifest"])
        metadata = json.loads(manifest.read_text())
        if metadata["release"] != pin or metadata["sdk"] != spec["sdk"]:
            raise ValueError(f"SDK contract differs from the release plan for {stem}")
        if metadata["sdk"]["role"] == "sysroot":
            (directory / f"{stem}.json").write_text(json.dumps(metadata["sdk"]["abi"]))
        download(
            f"{url}/component.tar.zst", directory / f"{stem}.tar.zst", entry["artifact"]
        )


if __name__ == "__main__":
    fetch(json.load(sys.stdin), Path(os.environ["TINE_SDK_ARCHIVES"]))
