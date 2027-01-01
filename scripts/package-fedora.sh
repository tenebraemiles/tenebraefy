#!/bin/sh
# Build a Fedora RPM package from this source tree. Writes dist/tenebraefy-*.rpm.
# Run on Fedora (or inside a fedora:latest container) with build dependencies installed.
#
# Usage:
#   scripts/package-fedora.sh            # uses version from cmd/tenebraefy/main.go
#   VERSION=0.1.0 scripts/package-fedora.sh
set -eu

ROOT=$(cd "$(dirname "$0")/.." && pwd)
cd "$ROOT"

NAME=tenebraefy
VERSION=${VERSION:-$(sed -n 's/^var version = "\(.*\)"/\1/p' cmd/tenebraefy/main.go | head -1)}
VERSION=${VERSION:-0.1.0}
OUT=${OUT_DIR:-"$ROOT/dist"}

WORK=$(mktemp -d "${TMPDIR:-/tmp}/${NAME}-rpm.XXXXXX")
trap 'rm -rf "$WORK"' EXIT

mkdir -p "$WORK/BUILD" "$WORK/BUILDROOT" "$WORK/RPMS" "$WORK/SOURCES" "$WORK/SPECS" "$WORK/SRPMS" "$OUT"

if [ -d "$ROOT/.git" ] && command -v git >/dev/null 2>&1; then
    git config --global --add safe.directory "$ROOT" 2>/dev/null || true
    git archive --format=tar.gz --prefix="${NAME}-${VERSION}/" HEAD > "$WORK/SOURCES/${NAME}-${VERSION}.tar.gz"
else
    tar --exclude='./dist' --exclude='./.git' --exclude='./.claude' --exclude="./${NAME}" \
        --transform "s,^\.,${NAME}-${VERSION}," \
        -czf "$WORK/SOURCES/${NAME}-${VERSION}.tar.gz" .
fi

cp "packaging/rpm/${NAME}.spec" "$WORK/SPECS/${NAME}.spec"
rpmbuild --define "_topdir $WORK" --define "_version $VERSION" -bb "$WORK/SPECS/${NAME}.spec"

rm -f "$OUT"/${NAME}-*.rpm
cp "$WORK"/RPMS/*/*.rpm "$OUT"/
ls -lh "$OUT"/${NAME}-*.rpm
