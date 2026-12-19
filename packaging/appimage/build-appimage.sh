#!/usr/bin/env bash
set -euo pipefail

VERSION="${1:?usage: build-appimage.sh <version> [out-dir]}"
OUT_DIR="${2:-dist}"
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"

WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

APPDIR="${WORK}/AppDir"
mkdir -p "${APPDIR}/usr/bin"

echo "Building tenebraefy ${VERSION} for AppImage..."
(
  cd "${ROOT}"
  CGO_ENABLED=1 go build -buildvcs=false -trimpath -ldflags "-s -w -X main.version=${VERSION}" \
    -o "${APPDIR}/usr/bin/tenebraefy" ./cmd/tenebraefy
)

install -Dm644 "${ROOT}/packaging/tenebraefy.desktop" \
  "${APPDIR}/usr/share/applications/tenebraefy.desktop"
install -Dm644 "${ROOT}/assets/tenebraefy.svg" \
  "${APPDIR}/usr/share/icons/hicolor/scalable/apps/tenebraefy.svg"
install -Dm644 "${ROOT}/assets/icons/256.png" \
  "${APPDIR}/usr/share/icons/hicolor/256x256/apps/tenebraefy.png"
install -Dm644 "${ROOT}/assets/icons/256.png" \
  "${APPDIR}/tenebraefy.png"

# Fetch linuxdeploy & Qt plugin (extracted so FUSE is not required in CI containers).
TOOLS="${WORK}/tools"
mkdir -p "${TOOLS}"
curl -fsSL -o "${TOOLS}/linuxdeploy-x86_64.AppImage" \
  https://github.com/linuxdeploy/linuxdeploy/releases/download/continuous/linuxdeploy-x86_64.AppImage
curl -fsSL -o "${TOOLS}/linuxdeploy-plugin-qt-x86_64.AppImage" \
  https://github.com/linuxdeploy/linuxdeploy-plugin-qt/releases/download/continuous/linuxdeploy-plugin-qt-x86_64.AppImage
chmod +x "${TOOLS}/linuxdeploy-x86_64.AppImage" "${TOOLS}/linuxdeploy-plugin-qt-x86_64.AppImage"

export APPIMAGE_EXTRACT_AND_RUN=1
export PATH="${TOOLS}:${PATH}"
export QMAKE="${QMAKE:-$(command -v qmake6 || command -v /usr/lib/qt6/bin/qmake || command -v qmake)}"
export EXTRA_QT_PLUGINS="iconengines;imageformats;wayland-shell-integration;wayland-decoration-client;wayland-graphics-integration-client"
export LDAI_OUTPUT="${WORK}/Tenebraefy-${VERSION}-x86_64.AppImage"

(
  cd "${WORK}"
  "${TOOLS}/linuxdeploy-x86_64.AppImage" \
    --appdir "${APPDIR}" \
    --desktop-file "${APPDIR}/usr/share/applications/tenebraefy.desktop" \
    --icon-file "${APPDIR}/usr/share/icons/hicolor/256x256/apps/tenebraefy.png" \
    --plugin qt \
    --output appimage
)

mkdir -p "${OUT_DIR}"
OUT_FILE="${OUT_DIR}/Tenebraefy-${VERSION}-x86_64.AppImage"
mv "${LDAI_OUTPUT}" "${OUT_FILE}"
chmod +x "${OUT_FILE}"
echo "Created ${OUT_FILE}"
