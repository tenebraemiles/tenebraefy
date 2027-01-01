#!/bin/sh
# Install tenebraefy for the current user: binary, application icons and launcher entry.
#
#   scripts/install-user.sh            # build and install into ~/.local
#   scripts/install-user.sh --uninstall
#
# Installs:
#   ~/.local/bin/tenebraefy
#   ~/.local/share/icons/hicolor/{scalable,16x16,22x22,24x24,32x32,48x48,64x64,128x128,256x256}/apps/tenebraefy.*
#   ~/.local/share/applications/tenebraefy.desktop
set -eu

ROOT=$(cd "$(dirname "$0")/.." && pwd)
PREFIX=${PREFIX:-"$HOME/.local"}
BIN_DIR="$PREFIX/bin"
ICON_DIR="$PREFIX/share/icons/hicolor"
APP_DIR="$PREFIX/share/applications"
NAME=tenebraefy
PNG_SIZES="16 22 24 32 48 64 128 256"

refresh_caches() {
    command -v gtk-update-icon-cache >/dev/null 2>&1 && gtk-update-icon-cache -q -t "$ICON_DIR" 2>/dev/null || true
    command -v update-desktop-database >/dev/null 2>&1 && update-desktop-database -q "$APP_DIR" 2>/dev/null || true
    command -v kbuildsycoca6 >/dev/null 2>&1 && kbuildsycoca6 >/dev/null 2>&1 || true
}

if [ "${1:-}" = "--uninstall" ]; then
    rm -f "$BIN_DIR/$NAME" "$APP_DIR/$NAME.desktop" "$ICON_DIR/scalable/apps/$NAME.svg"
    for size in $PNG_SIZES; do
        rm -f "$ICON_DIR/${size}x${size}/apps/$NAME.png"
    done
    refresh_caches
    echo "Uninstalled $NAME from $PREFIX"
    exit 0
fi

VERSION=${VERSION:-$(sed -n 's/^var version = "\(.*\)"/\1/p' "$ROOT/cmd/tenebraefy/main.go" | head -1)}
VERSION=${VERSION:-0.1.0}

TMP_BIN=$(mktemp "${TMPDIR:-/tmp}/${NAME}.XXXXXX")
trap 'rm -f "$TMP_BIN"' EXIT

(
    cd "$ROOT"
    CGO_ENABLED=1 go build -trimpath -ldflags "-s -w -X main.version=$VERSION" \
        -o "$TMP_BIN" ./cmd/tenebraefy
)

install -Dm755 "$TMP_BIN" "$BIN_DIR/$NAME"
install -Dm644 "$ROOT/assets/$NAME.svg" "$ICON_DIR/scalable/apps/$NAME.svg"

for size in $PNG_SIZES; do
    if [ -f "$ROOT/assets/icons/${size}.png" ]; then
        install -Dm644 "$ROOT/assets/icons/${size}.png" "$ICON_DIR/${size}x${size}/apps/$NAME.png"
    elif command -v rsvg-convert >/dev/null 2>&1; then
        mkdir -p "$ICON_DIR/${size}x${size}/apps"
        rsvg-convert -w "$size" -h "$size" "$ROOT/assets/$NAME.svg" -o "$ICON_DIR/${size}x${size}/apps/$NAME.png"
    fi
done

# Point the launcher at the installed binary so it works even if ~/.local/bin isn't on PATH.
mkdir -p "$APP_DIR"
sed "s|^Exec=.*|Exec=$BIN_DIR/$NAME|" "$ROOT/packaging/$NAME.desktop" > "$APP_DIR/$NAME.desktop"
chmod 644 "$APP_DIR/$NAME.desktop"

refresh_caches
echo "Installed $NAME ($VERSION) into $PREFIX"
