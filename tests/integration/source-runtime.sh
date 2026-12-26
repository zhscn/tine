#!/usr/bin/env bash
set -euo pipefail
archives=${TINE_SDK_ARCHIVES:?set TINE_SDK_ARCHIVES to the SDK archive directory}
triple=x86_64-unknown-linux-gnu
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export LLVM_PREFIX="$work/clang"
export TINE_RUNTIME_PREFIX="$work/runtime"
export TINE_SYSROOT="$work/sysroot"
export TINE_RUNTIME_SOURCES="$archives/source.tar.zst"
mkdir -p "$LLVM_PREFIX" "$TINE_RUNTIME_PREFIX" "$TINE_SYSROOT"
tar -xf "$archives/clang.tar.zst" -C "$LLVM_PREFIX"
tar -xf "$archives/libcxx-$triple.tar.zst" -C "$TINE_RUNTIME_PREFIX"
tar -xf "$archives/el7-$triple.tar.zst" -C "$TINE_SYSROOT"
python3 "$(dirname "$0")/integration.py" Project.test_source_runtime
