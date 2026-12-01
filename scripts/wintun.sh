#!/usr/bin/env bash
# Fetches Wintun (wintun.net, signed by WireGuard LLC; its license allows
# shipping it) and puts wintun.dll for amd64 and arm64 where the Windows
# build embeds it (internal/wintun/dll/<arch>/). Run before building
# cerver.exe for Windows; the zip must match the pinned checksum.
set -euo pipefail
VERSION=0.14.1
SHA256=07c256185d6ee3652e09fa55c0b673e2624b565e02c4b9091c79ca7d2f24ef51
root="$(cd "$(dirname "$0")/.." && pwd)"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
curl -fsSL -o "$tmp/wintun.zip" "https://www.wintun.net/builds/wintun-$VERSION.zip"
if command -v sha256sum >/dev/null; then
  got=$(sha256sum "$tmp/wintun.zip" | cut -d' ' -f1)
else
  got=$(shasum -a 256 "$tmp/wintun.zip" | cut -d' ' -f1)
fi
if [ "$got" != "$SHA256" ]; then
  echo "wintun-$VERSION.zip failed its checksum ($got); not using it" >&2
  exit 1
fi
if command -v unzip >/dev/null; then
  (cd "$tmp" && unzip -q wintun.zip)
else
  (cd "$tmp" && python -m zipfile -e wintun.zip .) # Git Bash on Windows has no unzip
fi
for arch in amd64 arm64; do
  cp "$tmp/wintun/bin/$arch/wintun.dll" "$root/internal/wintun/dll/$arch/wintun.dll"
done
echo "wintun $VERSION in place for amd64 and arm64"
