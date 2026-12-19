package ui

import (
	"io/fs"

	qt "github.com/mappu/miqt/qt6"

	"github.com/tenebraemiles/tenebraefy/assets"
)

var cachedAppIcon *qt.QIcon

// AppIcon is the application icon, with a pixmap for each rendered size so
// that Qt never has to scale it. Must be called from the Qt main thread.
func AppIcon() *qt.QIcon {
	if cachedAppIcon != nil {
		return cachedAppIcon
	}

	icon := qt.NewQIcon()
	files, _ := fs.Glob(assets.IconPNGs, "icons/*.png")
	for _, name := range files {
		data, err := assets.IconPNGs.ReadFile(name)
		if err != nil {
			continue
		}
		pixmap := qt.NewQPixmap()
		if pixmap.LoadFromDataWithData(data) {
			icon.AddPixmap(pixmap)
		}
		pixmap.Delete()
	}
	cachedAppIcon = icon
	return icon
}
