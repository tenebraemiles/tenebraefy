#!/bin/sh
# Renders tenebraefy.svg to the PNG sizes embedded in the binary.
set -eu
cd "$(dirname "$0")"
mkdir -p icons
for size in 16 22 24 32 48 64 128 256; do
	rsvg-convert -w "$size" -h "$size" tenebraefy.svg -o "icons/$size.png"
done
