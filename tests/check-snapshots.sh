#!/usr/bin/env bash
# Compare Git trees so deleted files and changes to executable bits also count.
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"

compare() {
    local repo=$1 ref=$2 path=$3 dest=$4
    git fetch --no-tags --depth=1 "https://github.com/zhscn/$repo.git" "$ref"
    echo "$dest against $repo $ref ($(git rev-parse FETCH_HEAD))"
    git diff --exit-code "FETCH_HEAD:$path" "HEAD:$dest"
}

compare rules_cppm refs/tags/v0.8.0 rules starter/common/buck/rules_cppm
compare clangup refs/heads/main internal/cmk/cxxmodules internal/cxxmodules
