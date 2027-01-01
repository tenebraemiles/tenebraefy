package ui

import (
	"math"
	"runtime"

	qt "github.com/mappu/miqt/qt6"
)

type fallbackIconCacheKey struct {
	fg  uint32
	sel uint32
}

var (
	fallbackIconKey        fallbackIconCacheKey
	fallbackIcons          map[string]*qt.QIcon
	fallbackHighlightIcons map[string]*qt.QIcon
)

// iconPaletteColors resolves high-contrast foreground colors from the active
// QApplication widget palette for normal, disabled, and selected/highlighted
// icon states.
func iconPaletteColors() (fg, disFg, selFg *qt.QColor) {
	pal := qt.QApplication_Palette(nil)
	if pal == nil {
		pal = qt.QGuiApplication_Palette()
	}

	bg := pal.ColorWithCr(qt.QPalette__Window)
	dark := bg.Lightness() < 128

	fg = pal.ColorWithCr(qt.QPalette__ButtonText)
	if dark && fg.Lightness() < 140 {
		fg = qt.QColor_FromRgb2(240, 242, 245)
	} else if !dark && fg.Lightness() > 140 {
		fg = qt.QColor_FromRgb2(28, 28, 30)
	}

	disFg = qt.QColor_FromRgb3(fg.Red(), fg.Green(), fg.Blue(), 96)

	hl := pal.ColorWithCr(qt.QPalette__Highlight)
	selFg = pal.ColorWithCr(qt.QPalette__HighlightedText)
	if hl.Lightness() < 150 && selFg.Lightness() < 180 {
		selFg = qt.QColor_FromRgb2(255, 255, 255)
	} else if hl.Lightness() >= 150 && selFg.Lightness() > 120 {
		selFg = qt.QColor_FromRgb2(20, 20, 22)
	}

	return fg, disFg, selFg
}

func ensureFallbackIconCache(fg, selFg *qt.QColor) {
	key := fallbackIconCacheKey{
		fg:  uint32(fg.Rgba()),
		sel: uint32(selFg.Rgba()),
	}
	if fallbackIcons == nil || fallbackIconKey != key {
		fallbackIconKey = key
		fallbackIcons = make(map[string]*qt.QIcon, 24)
		fallbackHighlightIcons = make(map[string]*qt.QIcon, 4)
	}
}

// uiIcon returns the native desktop theme icon when available (e.g., Breeze on
// KDE Plasma / Linux), and draws a cached, crisp HiDPI multi-state vector icon
// with QPainter on Windows (bypassing Qt 6's qwindows.dll Segoe Fluent glyph
// engine, which intercepts a subset of Freedesktop names and caches stale
// Normal-state colors across Light/Dark palette switches until hovered).
// Must be called on the Qt main thread.
func uiIcon(name string) *qt.QIcon {
	if runtime.GOOS != "windows" {
		if ic := qt.QIcon_FromTheme(name); ic != nil && !ic.IsNull() {
			return ic
		}
	}
	fg, disFg, selFg := iconPaletteColors()
	ensureFallbackIconCache(fg, selFg)
	if cached, ok := fallbackIcons[name]; ok {
		return cached
	}
	ic := buildFallbackIcon(name, fg, disFg, selFg, false)
	if ic != nil {
		fallbackIcons[name] = ic
	}
	return ic
}

// uiHighlightCheckedIcon behaves like uiIcon, except when checked (QIcon::On)
// its fallback pixmap uses the palette's HighlightedText color — suited for
// buttons styled with `background: palette(highlight)` when checked.
func uiHighlightCheckedIcon(name string) *qt.QIcon {
	if runtime.GOOS != "windows" {
		if ic := qt.QIcon_FromTheme(name); ic != nil && !ic.IsNull() {
			return ic
		}
	}
	fg, disFg, selFg := iconPaletteColors()
	ensureFallbackIconCache(fg, selFg)
	if cached, ok := fallbackHighlightIcons[name]; ok {
		return cached
	}
	ic := buildFallbackIcon(name, fg, disFg, selFg, true)
	if ic != nil {
		fallbackHighlightIcons[name] = ic
	}
	return ic
}

func buildFallbackIcon(name string, fg, disFg, selFg *qt.QColor, highlightWhenChecked bool) *qt.QIcon {
	// QPixmap_FromImage already attaches a GoGC finalizer in MIQT, so do not
	// call Delete() on these pixmaps (doing so causes a double-free on GC).
	normalPix := renderFallbackPixmap(name, fg, false)
	if normalPix == nil {
		return nil
	}
	disabledPix := renderFallbackPixmap(name, disFg, true)
	selectedPix := renderFallbackPixmap(name, selFg, false)

	ic := qt.NewQIcon()
	if highlightWhenChecked {
		ic.AddPixmap3(normalPix, qt.QIcon__Normal, qt.QIcon__Off)
		ic.AddPixmap3(normalPix, qt.QIcon__Active, qt.QIcon__Off)
		if selectedPix != nil {
			ic.AddPixmap3(selectedPix, qt.QIcon__Normal, qt.QIcon__On)
			ic.AddPixmap3(selectedPix, qt.QIcon__Active, qt.QIcon__On)
			ic.AddPixmap2(selectedPix, qt.QIcon__Selected)
		}
	} else {
		ic.AddPixmap2(normalPix, qt.QIcon__Normal)
		ic.AddPixmap2(normalPix, qt.QIcon__Active)
		if selectedPix != nil {
			ic.AddPixmap2(selectedPix, qt.QIcon__Selected)
		}
	}
	if disabledPix != nil {
		ic.AddPixmap2(disabledPix, qt.QIcon__Disabled)
	}
	ic.GoGC()
	return ic
}

func renderFallbackPixmap(name string, fg *qt.QColor, disabled bool) *qt.QPixmap {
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
	pen.SetWidthF(1.75)
	pen.SetCapStyle(qt.RoundCap)
	pen.SetJoinStyle(qt.RoundJoin)
	p.SetPenWithPen(pen)
	defer pen.Delete()

	fillBrush := qt.NewQBrush3(fg)
	defer fillBrush.Delete()

	path := qt.NewQPainterPath()
	defer path.Delete()

	drawn := true
	switch name {
	case "media-playback-start":
		path.MoveTo2(6.5, 4.5)
		path.LineTo2(19.5, 12)
		path.LineTo2(6.5, 19.5)
		path.CloseSubpath()
		pen.SetWidthF(1.4)
		p.SetPenWithPen(pen)
		p.SetBrush(fillBrush)
		p.DrawPath(path)

	case "media-playback-pause":
		path.AddRoundedRect2(5.5, 4.5, 4.5, 15, 1.3, 1.3)
		path.AddRoundedRect2(14, 4.5, 4.5, 15, 1.3, 1.3)
		p.FillPath(path, fillBrush)

	case "media-skip-backward":
		bar := qt.NewQPainterPath()
		bar.AddRoundedRect2(4.5, 5, 2.4, 14, 1.0, 1.0)
		p.FillPath(bar, fillBrush)
		bar.Delete()

		path.MoveTo2(19, 5.5)
		path.LineTo2(9.2, 12)
		path.LineTo2(19, 18.5)
		path.CloseSubpath()
		pen.SetWidthF(1.3)
		p.SetPenWithPen(pen)
		p.SetBrush(fillBrush)
		p.DrawPath(path)

	case "media-skip-forward":
		path.MoveTo2(5, 5.5)
		path.LineTo2(14.8, 12)
		path.LineTo2(5, 18.5)
		path.CloseSubpath()
		pen.SetWidthF(1.3)
		p.SetPenWithPen(pen)
		p.SetBrush(fillBrush)
		p.DrawPath(path)

		bar := qt.NewQPainterPath()
		bar.AddRoundedRect2(17.1, 5, 2.4, 14, 1.0, 1.0)
		p.FillPath(bar, fillBrush)
		bar.Delete()

	case "audio-volume-high":
		path.MoveTo2(3.5, 9.5)
		path.LineTo2(7.5, 9.5)
		path.LineTo2(12.2, 5.5)
		path.LineTo2(12.2, 18.5)
		path.LineTo2(7.5, 14.5)
		path.LineTo2(3.5, 14.5)
		path.CloseSubpath()
		pen.SetWidthF(1.2)
		p.SetPenWithPen(pen)
		p.SetBrush(fillBrush)
		p.DrawPath(path)

		waves := qt.NewQPainterPath()
		waves.ArcMoveTo2(10.5, 8.2, 6, 7.6, -42)
		waves.ArcTo2(10.5, 8.2, 6, 7.6, -42, 84)
		waves.ArcMoveTo2(12.5, 5.2, 8, 13.6, -45)
		waves.ArcTo2(12.5, 5.2, 8, 13.6, -45, 90)
		pen.SetWidthF(1.75)
		p.SetPenWithPen(pen)
		noBrush := qt.NewQBrush2(qt.NoBrush)
		p.SetBrush(noBrush)
		p.DrawPath(waves)
		noBrush.Delete()
		waves.Delete()

	case "audio-volume-muted":
		path.MoveTo2(3.5, 9.5)
		path.LineTo2(7.5, 9.5)
		path.LineTo2(12.2, 5.5)
		path.LineTo2(12.2, 18.5)
		path.LineTo2(7.5, 14.5)
		path.LineTo2(3.5, 14.5)
		path.CloseSubpath()
		pen.SetWidthF(1.2)
		p.SetPenWithPen(pen)
		p.SetBrush(fillBrush)
		p.DrawPath(path)

		cross := qt.NewQPainterPath()
		cross.MoveTo2(15.5, 9.2)
		cross.LineTo2(20.5, 14.8)
		cross.MoveTo2(20.5, 9.2)
		cross.LineTo2(15.5, 14.8)
		pen.SetWidthF(1.85)
		p.SetPenWithPen(pen)
		noBrush := qt.NewQBrush2(qt.NoBrush)
		p.SetBrush(noBrush)
		p.DrawPath(cross)
		noBrush.Delete()
		cross.Delete()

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
		alpha := 255
		if disabled {
			alpha = 110
		}
		gold := qt.QColor_FromRgb3(245, 194, 46, alpha)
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

	case "view-media-equalizer":
		// Three vertical fader rails with crisp slider knobs.
		path.MoveTo2(6, 4.5)
		path.LineTo2(6, 19.5)
		path.MoveTo2(12, 4.5)
		path.LineTo2(12, 19.5)
		path.MoveTo2(18, 4.5)
		path.LineTo2(18, 19.5)
		p.DrawPath(path)

		knobs := qt.NewQPainterPath()
		knobs.AddEllipse2(3.8, 7.2, 4.4, 4.4)
		knobs.AddEllipse2(9.8, 12.8, 4.4, 4.4)
		knobs.AddEllipse2(15.8, 6.2, 4.4, 4.4)
		p.FillPath(knobs, fillBrush)
		knobs.Delete()

	case "view-media-visualizer":
		// Five crisp balanced audio spectrum bars with rounded caps.
		bars := [5]struct {
			x, h float64
		}{
			{4.0, 7.0},
			{7.5, 13.5},
			{11.0, 17.0},
			{14.5, 11.5},
			{18.0, 8.5},
		}
		for _, b := range bars {
			path.AddRoundedRect2(b.x, 20.0-b.h, 2.2, b.h, 1.1, 1.1)
		}
		p.FillPath(path, fillBrush)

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

	case "media-album-cover":
		path.AddRoundedRect2(3.5, 3.5, 17, 17, 2.4, 2.4)
		path.AddEllipse2(7.5, 7.5, 9, 9)
		p.DrawPath(path)
		dot := qt.NewQPainterPath()
		dot.AddEllipse2(10.7, 10.7, 2.6, 2.6)
		p.FillPath(dot, fillBrush)
		dot.Delete()

	case "view-media-artist", "user-identity":
		path.AddEllipse2(8.5, 4, 7, 7)
		path.ArcMoveTo2(4.5, 13, 15, 12, 0)
		path.ArcTo2(4.5, 13, 15, 12, 0, 180)
		p.DrawPath(path)

	case "view-media-lyrics":
		path.MoveTo2(10, 16.8)
		path.LineTo2(10, 6)
		path.LineTo2(18.5, 4.5)
		path.LineTo2(18.5, 14.8)
		p.DrawPath(path)

		heads := qt.NewQPainterPath()
		heads.AddEllipse2(5.6, 15, 4.8, 3.8)
		heads.AddEllipse2(14.1, 13.2, 4.8, 3.8)
		p.FillPath(heads, fillBrush)
		heads.Delete()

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
	return pix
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
