#!/bin/sh
# Package tenebraefy as a self-contained AppImage that runs on most Linux distributions.
# Writes dist/Tenebraefy-<version>-x86_64.AppImage.
#
# Usage:
#   scripts/package-appimage.sh
#   VERSION=0.1.0 QMAKE=/usr/bin/qmake6 scripts/package-appimage.sh
set -eu

ROOT=$(cd "$(dirname "$0")/.." && pwd)
cd "$ROOT"

NAME=tenebraefy
VERSION=${VERSION:-$(sed -n 's/^var version = "\(.*\)"/\1/p' cmd/tenebraefy/main.go | head -1)}
VERSION=${VERSION:-0.1.0}
OUT=${OUT_DIR:-"$ROOT/dist"}
QMAKE=${QMAKE:-$(command -v qmake6 || command -v /usr/lib/qt6/bin/qmake || command -v qmake)}
export QMAKE

echo "Packaging Tenebraefy $VERSION (Qt $("$QMAKE" -query QT_VERSION))..."

WORK=$(mktemp -d "${TMPDIR:-/tmp}/${NAME}-appimage.XXXXXX")
trap 'rm -rf "$WORK"' EXIT

APPDIR="$WORK/AppDir"
mkdir -p "$APPDIR/usr/bin" "$OUT"

CGO_ENABLED=1 go build -buildvcs=false -trimpath \
    -ldflags "-s -w -X main.version=$VERSION" \
    -o "$APPDIR/usr/bin/$NAME" ./cmd/tenebraefy

install -Dm644 "packaging/$NAME.desktop" "$APPDIR/usr/share/applications/$NAME.desktop"
install -Dm644 "assets/$NAME.svg" "$APPDIR/usr/share/icons/hicolor/scalable/apps/$NAME.svg"
install -Dm644 "assets/icons/256.png" "$APPDIR/usr/share/icons/hicolor/256x256/apps/$NAME.png"
install -Dm644 "assets/icons/256.png" "$APPDIR/$NAME.png"

DOC="$APPDIR/usr/share/doc/$NAME"
install -Dm644 LICENSE "$DOC/LICENSE"
if [ -f THIRD-PARTY-NOTICES.md ]; then
    install -Dm644 THIRD-PARTY-NOTICES.md "$DOC/THIRD-PARTY-NOTICES.md"
fi

# Cache linuxdeploy & Qt plugin (extract-and-run works inside containers without FUSE).
TOOLS="$OUT/.appimage-tools"
mkdir -p "$TOOLS"
for tool in linuxdeploy linuxdeploy-plugin-qt; do
    file="$TOOLS/$tool-x86_64.AppImage"
    if [ ! -x "$file" ]; then
        curl -fsSL -o "$file" \
            "https://github.com/linuxdeploy/$tool/releases/download/continuous/$tool-x86_64.AppImage"
        chmod +x "$file"
    fi
done

export APPIMAGE_EXTRACT_AND_RUN=1
export PATH="$TOOLS:$PATH"
export EXTRA_QT_PLUGINS="iconengines;imageformats;wayland-shell-integration;wayland-decoration-client;wayland-graphics-integration-client"
export LDAI_OUTPUT="$WORK/Tenebraefy-${VERSION}-x86_64.AppImage"

(
    cd "$WORK"
    "$TOOLS/linuxdeploy-x86_64.AppImage" \
        --appdir "$APPDIR" \
        --desktop-file "$APPDIR/usr/share/applications/$NAME.desktop" \
        --icon-file "$APPDIR/usr/share/icons/hicolor/256x256/apps/$NAME.png" \
        --plugin qt \
        --output appimage
)

OUT_FILE="$OUT/Tenebraefy-${VERSION}-x86_64.AppImage"
mv "$LDAI_OUTPUT" "$OUT_FILE"
chmod +x "$OUT_FILE"
ls -lh "$OUT_FILE"
