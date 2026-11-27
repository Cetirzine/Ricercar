#!/usr/bin/env bash
# Collects the packages `mygo build` made into build/release/, with release-friendly names and
# SHA256SUMS. Usage: scripts/package-release.sh <version>
set -euo pipefail
v="${1:?version, e.g. 0.1.0}"
out=build/release
rm -rf "$out" && mkdir -p "$out"
[ -f "build/darwin-universal/ricercar-$v.dmg" ] && cp "build/darwin-universal/ricercar-$v.dmg" "$out/ricercar-$v-macos-universal.dmg"
for arch in amd64 arm64; do
  if [ -f "build/windows-$arch/Ricercar.exe" ]; then
    tmp=$(mktemp -d); mkdir "$tmp/Ricercar"
    cp "build/windows-$arch/Ricercar.exe" LICENSE NOTICE THIRD_PARTY_NOTICES.md "$tmp/Ricercar/"
    (cd "$tmp" && zip -qr "ricercar-$v-windows-$arch.zip" Ricercar)
    mv "$tmp/ricercar-$v-windows-$arch.zip" "$out/"; rm -rf "$tmp"
  fi
  d="build/linux-$arch"
  [ -d "$d" ] && cp "$d"/*.deb "$d"/*.rpm "$d"/ricercar-$v-linux-$arch.tar.gz "$out/" 2>/dev/null || true
done
(cd "$out" && shasum -a 256 * > SHA256SUMS)
ls -la "$out"
