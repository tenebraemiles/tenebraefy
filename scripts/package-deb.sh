#!/bin/sh
# Build a Debian/Ubuntu .deb package from this source tree with full KDE Frameworks 6 integration.
# Writes dist/tenebraefy-<version>-<distro>-<arch>.deb.
#
# Usage:
#   scripts/package-deb.sh               # auto-detects distro tag from /etc/os-release
#   scripts/package-deb.sh debian13      # explicit distro tag
#   scripts/package-deb.sh ubuntu26.04
#   VERSION=0.1.0 scripts/package-deb.sh
set -eu

ROOT=$(cd "$(dirname "$0")/.." && pwd)
cd "$ROOT"

NAME=tenebraefy
VERSION=${VERSION:-$(sed -n 's/^var version = "\(.*\)"/\1/p' cmd/tenebraefy/main.go | head -1)}
VERSION=${VERSION:-0.1.0}
ARCH=$(dpkg --print-architecture)
OUT=${OUT_DIR:-"$ROOT/dist"}

if [ -n "${1:-}" ]; then
    DISTRO="$1"
elif [ -r /etc/os-release ]; then
    # shellcheck disable=SC1091
    . /etc/os-release
    DISTRO="${ID:-linux}${VERSION_ID:-}"
else
    DISTRO="deb"
fi

echo "Building $NAME $VERSION ($DISTRO, $ARCH)..."

WORK=$(mktemp -d "${TMPDIR:-/tmp}/${NAME}-deb.XXXXXX")
trap 'rm -rf "$WORK"' EXIT

STAGE="$WORK/stage"
mkdir -p "$STAGE/DEBIAN" "$OUT"

CGO_ENABLED=1 go build -buildvcs=false -trimpath \
    -ldflags "-s -w -X main.version=$VERSION" \
    -o "$STAGE/usr/bin/$NAME" ./cmd/tenebraefy

install -Dm644 "packaging/$NAME.desktop" "$STAGE/usr/share/applications/$NAME.desktop"
if command -v desktop-file-validate >/dev/null 2>&1; then
    desktop-file-validate "$STAGE/usr/share/applications/$NAME.desktop"
fi
install -Dm644 "assets/$NAME.svg" "$STAGE/usr/share/icons/hicolor/scalable/apps/$NAME.svg"

for size in 16 22 24 32 48 64 128 256; do
    install -Dm644 "assets/icons/${size}.png" \
        "$STAGE/usr/share/icons/hicolor/${size}x${size}/apps/$NAME.png"
done

DOC="$STAGE/usr/share/doc/$NAME"
install -Dm644 LICENSE "$DOC/copyright"
if [ -f THIRD-PARTY-NOTICES.md ]; then
    install -Dm644 THIRD-PARTY-NOTICES.md "$DOC/THIRD-PARTY-NOTICES.md"
fi

# Compute exact shared-library dependencies (Qt 6, KF6, ALSA, FLAC, Vorbis, mpg123, glibc) via dpkg-shlibdeps.
SHLIBS_TMP="$WORK/shlibs"
mkdir -p "$SHLIBS_TMP/debian"
cat > "$SHLIBS_TMP/debian/control" <<EOF
Source: $NAME
Section: sound
Priority: optional
Maintainer: tenebraemiles <https://github.com/tenebraemiles/tenebraefy>

Package: $NAME
Architecture: $ARCH
Description: Native KDE Frameworks 6 / Qt 6 Spotify client written in Go
EOF
SHLIB_DEPS=$(cd "$SHLIBS_TMP" && dpkg-shlibdeps -O "$STAGE/usr/bin/$NAME" | sed -n 's/^shlibs:Depends=//p')

INSTALLED_KB=$(du -sk "$STAGE/usr" | awk '{print $1}')

cat > "$STAGE/DEBIAN/control" <<EOF
Package: $NAME
Version: ${VERSION}-1~${DISTRO}
Section: sound
Priority: optional
Architecture: $ARCH
Installed-Size: $INSTALLED_KB
Maintainer: tenebraemiles <https://github.com/tenebraemiles/tenebraefy>
Homepage: https://github.com/tenebraemiles/tenebraefy
Depends: ${SHLIB_DEPS}
Recommends: pipewire-pulse | pulseaudio, breeze-icon-theme, hicolor-icon-theme
Description: Native KDE Frameworks 6 / Qt 6 Spotify client written in Go
 Tenebraefy is a native KDE Frameworks 6 / Qt 6 Spotify client written in Go,
 with in-process go-librespot playback, MPRIS2, Spotify Connect, synced lyrics,
 and native KDE Plasma integration.
EOF

DEB_FILE="$OUT/${NAME}_${VERSION}-${DISTRO}_${ARCH}.deb"
rm -f "$DEB_FILE"
if command -v fakeroot >/dev/null 2>&1; then
    fakeroot dpkg-deb --build --root-owner-group "$STAGE" "$DEB_FILE"
else
    dpkg-deb --build --root-owner-group "$STAGE" "$DEB_FILE"
fi
ls -lh "$DEB_FILE"
