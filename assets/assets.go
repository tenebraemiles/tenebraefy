// Package assets embeds the application icon.
package assets

import "embed"

//go:generate sh render-icons.sh

// IconSVG is the application icon.
//
//go:embed tenebraefy.svg
var IconSVG []byte

// IconPNGs holds the icon rendered at the usual sizes, icons/<size>.png, so
// that showing it needs no SVG support at run time. Regenerate them with
// go generate after changing the SVG.
//
//go:embed icons/*.png
var IconPNGs embed.FS
