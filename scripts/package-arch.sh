#!/bin/sh
# Build an Arch Linux .pkg.tar.zst package from this source tree.
# Writes dist/tenebraefy-<version>-1-x86_64.pkg.tar.zst.
#
# Usage:
#   scripts/package-arch.sh              # uses version from cmd/tenebraefy/main.go
#   VERSION=0.1.0 scripts/package-arch.sh
set -eu

ROOT=$(cd "$(dirname "$0")/.." && pwd)
NAME=tenebraefy
VERSION=${VERSION:-$(sed -n 's/^var version = "\(.*\)"/\1/p' "$ROOT/cmd/tenebraefy/main.go" | head -1)}
VERSION=${VERSION:-0.1.0}
OUT=${OUT_DIR:-"$ROOT/dist"}

WORK=$(mktemp -d "${TMPDIR:-/tmp}/${NAME}-arch.XXXXXX")
trap 'rm -rf "$WORK"' EXIT

cp "$ROOT/packaging/arch/PKGBUILD" "$WORK/PKGBUILD"
sed -i "s/^pkgver=.*/pkgver=$VERSION/" "$WORK/PKGBUILD"

(
    cd "$WORK"
    TENEBRAEFY_LOCAL_SRC="$ROOT" makepkg -sf --noconfirm
)

mkdir -p "$OUT"
rm -f "$OUT"/${NAME}-*.pkg.tar.*
cp "$WORK"/${NAME}-*.pkg.tar.* "$OUT"/
ls -lh "$OUT"/${NAME}-*.pkg.tar.*
