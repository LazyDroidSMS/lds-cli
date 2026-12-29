#!/usr/bin/env bash
# Builds lds for all computers into dist/, with checksums: scripts/build.sh v0.1.0
set -euo pipefail
cd "$(dirname "$0")/.."

rm -rf dist
mkdir dist
for target in macos-arm64 macos-amd64 linux-arm64 linux-amd64 windows-amd64; do
  os="${target%-*}"
  file="lds-$target"
  if [ "$os" = windows ]; then file="$file.exe"; fi
  CGO_ENABLED=0 GOOS="${os/macos/darwin}" GOARCH="${target#*-}" \
    go build -trimpath -ldflags "-s -w -X main.version=${1:-test}" -o "dist/$file" .
done
cd dist
if command -v sha256sum >/dev/null; then sha256sum -- lds-*; else shasum -a 256 -- lds-*; fi > SHA256SUMS.txt
