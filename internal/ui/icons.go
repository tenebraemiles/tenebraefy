package ui

import (
	"math"

	qt "github.com/mappu/miqt/qt6"
)

var (
	fallbackIconColor uint32
	fallbackIcons     map[string]*qt.QIcon
)

// uiIcon returns the native desktop theme icon when available (e.g., Breeze on
// KDE Plasma / Linux), and falls back to a cached, crisp HiDPI vector icon
// drawn with QPainter on platforms without a Freedesktop icon theme (such as
// Windows 11). Must be called on the Qt main thread.
func uiIcon(name string) *qt.QIcon {
	if ic := qt.QIcon_FromTheme(name); ic != nil && !ic.IsNull() {
		return ic
	}
	fg := qt.QGuiApplication_Palette().ColorWithCr(qt.QPalette__WindowText)
	rgba := uint32(fg.Rgba())
	if fallbackIcons == nil || fallbackIconColor != rgba {
		fallbackIconColor = rgba
		fallbackIcons = make(map[string]*qt.QIcon, 16)
	}
	if cached, ok := fallbackIcons[name]; ok {
		return cached
	}
	ic := drawFallbackIcon(name, fg)
	if ic != nil {
		fallbackIcons[name] = ic
	}
	return ic
}

func drawFallbackIcon(name string, fg *qt.QColor) *qt.QIcon {
	const logical = 24
	const dpr = 2.0
	const px = int(logical * dpr)

	img := qt.NewQImage3(px, px, qt.QImage__Format_ARGB32_Premultiplied)
	defer img.Delete()
	img.Fill2(qt.Transparent)

	p := qt.NewQPainter2(img.QPaintDevice)
	defer p.Delete()
	p.SetRenderHint(qt.QPainter__Antialiasing)
	p.Scale(dpr, dpr)

	pen := qt.NewQPen3(fg)
	pen.SetWidthF(1.8)
	pen.SetCapStyle(qt.RoundCap)
	pen.SetJoinStyle(qt.RoundJoin)
	p.SetPenWithPen(pen)
	defer pen.Delete()

	path := qt.NewQPainterPath()
	defer path.Delete()

	drawn := true
	switch name {
	case "go-home":
		path.MoveTo2(3.5, 11.5)
		path.LineTo2(12, 4)
		path.LineTo2(20.5, 11.5)
		path.MoveTo2(6, 10)
		path.LineTo2(6, 19.5)
		path.LineTo2(18, 19.5)
		path.LineTo2(18, 10)
		path.MoveTo2(10, 19.5)
		path.LineTo2(10, 14)
		path.LineTo2(14, 14)
		path.LineTo2(14, 19.5)
		p.DrawPath(path)

	case "emblem-favorite":
		buildStarPath(path, 12, 12, 8.5, 3.8)
		gold := qt.QColor_FromRgb2(245, 194, 46)
		goldPen := qt.NewQPen3(gold)
		goldPen.SetWidthF(1.2)
		goldPen.SetJoinStyle(qt.RoundJoin)
		brush := qt.NewQBrush3(gold)
		p.SetPenWithPen(goldPen)
		p.SetBrush(brush)
		p.DrawPath(path)
		brush.Delete()
		goldPen.Delete()

	case "favorite":
		buildStarPath(path, 12, 12, 8.5, 3.8)
		p.DrawPath(path)

	case "media-playlist-shuffle":
		path.MoveTo2(3.5, 7)
		path.LineTo2(8, 7)
		path.LineTo2(15.5, 17)
		path.LineTo2(20, 17)
		path.MoveTo2(17.5, 14.5)
		path.LineTo2(20.2, 17)
		path.LineTo2(17.5, 19.5)
		path.MoveTo2(3.5, 17)
		path.LineTo2(8, 17)
		path.LineTo2(15.5, 7)
		path.LineTo2(20, 7)
		path.MoveTo2(17.5, 4.5)
		path.LineTo2(20.2, 7)
		path.LineTo2(17.5, 9.5)
		p.DrawPath(path)

	case "media-playlist-repeat", "media-playlist-repeat-song":
		path.MoveTo2(17.5, 4.5)
		path.LineTo2(20, 7)
		path.LineTo2(17.5, 9.5)
		path.MoveTo2(4, 11)
		path.LineTo2(4, 8.5)
		path.ArcTo2(4, 7, 3, 3, 180, -90)
		path.LineTo2(19.5, 7)
		path.MoveTo2(6.5, 19.5)
		path.LineTo2(4, 17)
		path.LineTo2(6.5, 14.5)
		path.MoveTo2(20, 13)
		path.LineTo2(20, 15.5)
		path.ArcTo2(17, 14, 3, 3, 0, -90)
		path.LineTo2(4.5, 17)
		p.DrawPath(path)
		if name == "media-playlist-repeat-song" {
			f := qt.NewQFont()
			f.SetBold(true)
			f.SetPixelSize(9)
			p.SetFont(f)
			p.DrawText7(8, 8, 8, 9, int(qt.AlignCenter), "1")
			f.Delete()
		}

	case "audio-speakers":
		path.AddRoundedRect2(5.5, 3.5, 13, 17, 2.2, 2.2)
		path.AddEllipse2(10.2, 6.2, 3.6, 3.6)
		path.AddEllipse2(8.5, 11.8, 7, 7)
		p.DrawPath(path)

	case "view-media-playlist":
		path.MoveTo2(4, 6.5)
		path.LineTo2(20, 6.5)
		path.MoveTo2(4, 12)
		path.LineTo2(20, 12)
		path.MoveTo2(4, 17.5)
		path.LineTo2(14, 17.5)
		p.DrawPath(path)

	case "media-optical":
		path.AddEllipse2(3.5, 3.5, 17, 17)
		path.AddEllipse2(9.5, 9.5, 5, 5)
		p.DrawPath(path)

	case "view-media-artist", "user-identity":
		path.AddEllipse2(8.5, 4, 7, 7)
		path.ArcMoveTo2(4.5, 13, 15, 12, 0)
		path.ArcTo2(4.5, 13, 15, 12, 0, 180)
		p.DrawPath(path)

	case "view-media-lyrics":
		path.MoveTo2(10, 17)
		path.LineTo2(10, 6)
		path.LineTo2(18.5, 4.5)
		path.LineTo2(18.5, 15)
		path.AddEllipse2(6, 15, 4.2, 3.6)
		path.AddEllipse2(14.5, 13.2, 4.2, 3.6)
		p.DrawPath(path)

	case "view-list-details":
		for _, y := range []float64{6.5, 12, 17.5} {
			path.MoveTo2(4, y)
			path.LineTo2(6, y)
			path.MoveTo2(9, y)
			path.LineTo2(20, y)
		}
		p.DrawPath(path)

	case "view-list-icons":
		path.AddRoundedRect2(4, 4, 6.5, 6.5, 1.5, 1.5)
		path.AddRoundedRect2(13.5, 4, 6.5, 6.5, 1.5, 1.5)
		path.AddRoundedRect2(4, 13.5, 6.5, 6.5, 1.5, 1.5)
		path.AddRoundedRect2(13.5, 13.5, 6.5, 6.5, 1.5, 1.5)
		p.DrawPath(path)

	case "view-refresh":
		path.ArcMoveTo2(4.5, 4.5, 15, 15, 35)
		path.ArcTo2(4.5, 4.5, 15, 15, 35, 290)
		path.MoveTo2(16.5, 5)
		path.LineTo2(19.5, 8)
		path.LineTo2(15.5, 9)
		p.DrawPath(path)

	case "list-add":
		path.MoveTo2(12, 4.5)
		path.LineTo2(12, 19.5)
		path.MoveTo2(4.5, 12)
		path.LineTo2(19.5, 12)
		p.DrawPath(path)

	case "preferences-desktop-font":
		f := qt.NewQFont()
		f.SetBold(true)
		f.SetPixelSize(13)
		p.SetFont(f)
		p.DrawText7(2, 3, 20, 18, int(qt.AlignCenter), "Aa")
		f.Delete()

	default:
		drawn = false
	}

	p.End()
	if !drawn {
		return nil
	}

	pix := qt.QPixmap_FromImage(img)
	pix.SetDevicePixelRatio(dpr)
	ic := qt.NewQIcon2(pix)
	ic.GoGC()
	return ic
}

func buildStarPath(path *qt.QPainterPath, cx, cy, outerR, innerR float64) {
	for i := range 10 {
		angle := -math.Pi/2 + float64(i)*math.Pi/5
		r := outerR
		if i%2 == 1 {
			r = innerR
		}
		x := cx + r*math.Cos(angle)
		y := cy + r*math.Sin(angle)
		if i == 0 {
			path.MoveTo2(x, y)
		} else {
			path.LineTo2(x, y)
		}
	}
	path.CloseSubpath()
}
