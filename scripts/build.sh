#!/usr/bin/env bash
# Local build with the version from git (git describe): e.g. 1.0.0 on a tag, 1.0.0-3-g657c1cf after it.
# Without a version (plain go build) the binary is "dev" and does not propose updates on its own.
set -euo pipefail
cd "$(dirname "$0")/.."
version="$(git describe --tags --always --dirty 2>/dev/null || echo dev)"
version="${version#v}"
out="${1:-hobstack}"
# On macOS a binary run outside HobStack.app is shown by its file name (Mission Control, Cmd+Tab, the Dock): name it
# HobStack. The file system ignores case, so ./hobstack keeps working, but writing over an existing "hobstack" would
# keep the old spelling: the old file is removed first (a running instance keeps its copy).
if [ -z "${1:-}" ] && [ "$(uname -s)" = "Darwin" ]; then
  out="HobStack"
  rm -f "$out"
fi
go build -ldflags "-X hobstack/internal/config.Version=${version}" -o "$out" ./cmd/hobstack
echo "built ${out} ${version}"
