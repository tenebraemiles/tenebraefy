#!/usr/bin/env bash
set -euo pipefail

VERSION="${1:?usage: build-deb.sh <version> [out-dir]}"
OUT_DIR="${2:-dist}"
ARCH="$(dpkg --print-architecture)"
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"

WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

PKG_DIR="${WORK}/tenebraefy_${VERSION}_${ARCH}"
mkdir -p "${PKG_DIR}/DEBIAN" "${WORK}/debian"

echo "Building tenebraefy ${VERSION} (${ARCH})..."
(
  cd "${ROOT}"
  CGO_ENABLED=1 go build -buildvcs=false -trimpath -ldflags "-s -w -X main.version=${VERSION}" \
    -o "${PKG_DIR}/usr/bin/tenebraefy" ./cmd/tenebraefy
)

install -Dm644 "${ROOT}/packaging/tenebraefy.desktop" \
  "${PKG_DIR}/usr/share/applications/tenebraefy.desktop"
install -Dm644 "${ROOT}/assets/tenebraefy.svg" \
  "${PKG_DIR}/usr/share/icons/hicolor/scalable/apps/tenebraefy.svg"
for size in 16 22 24 32 48 64 128 256; do
  install -Dm644 "${ROOT}/assets/icons/${size}.png" \
    "${PKG_DIR}/usr/share/icons/hicolor/${size}x${size}/apps/tenebraefy.png"
done
install -Dm644 "${ROOT}/LICENSE" \
  "${PKG_DIR}/usr/share/doc/tenebraefy/copyright"

# Compute exact shared library runtime dependencies for Debian/Ubuntu.
cat > "${WORK}/debian/control" <<'EOF'
Source: tenebraefy
Section: sound
Priority: optional
Maintainer: tenebraemiles <https://github.com/tenebraemiles/tenebraefy>

Package: tenebraefy
Architecture: any
EOF

SHLIBS="$(cd "${WORK}" && dpkg-shlibdeps -O "${PKG_DIR}/usr/bin/tenebraefy" | sed 's/^shlibs:Depends=//')"
INSTALLED_SIZE="$(du -sk "${PKG_DIR}/usr" | awk '{print $1}')"

cat > "${PKG_DIR}/DEBIAN/control" <<EOF
Package: tenebraefy
Version: ${VERSION}
Section: sound
Priority: optional
Architecture: ${ARCH}
Installed-Size: ${INSTALLED_SIZE}
Maintainer: tenebraemiles <https://github.com/tenebraemiles/tenebraefy>
Homepage: https://github.com/tenebraemiles/tenebraefy
Depends: ${SHLIBS}
Recommends: pipewire-pulse | pulseaudio, breeze-icon-theme
Description: Native KDE Frameworks 6 / Qt 6 Spotify client written in Go
 Tenebraefy is a native KDE Frameworks 6 / Qt 6 Spotify client written in Go,
 with in-process go-librespot playback, MPRIS2, Spotify Connect, synced lyrics,
 and native KDE Plasma integration.
EOF

mkdir -p "${OUT_DIR}"
OUT_FILE="${OUT_DIR}/tenebraefy_${VERSION}_${ARCH}.deb"
dpkg-deb --build --root-owner-group "${PKG_DIR}" "${OUT_FILE}"
echo "Created ${OUT_FILE}"
