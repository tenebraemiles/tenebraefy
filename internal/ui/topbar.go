package ui

import (
	"hash/fnv"
	"strings"
	"unicode"

	qt "github.com/mappu/miqt/qt6"
)

const avatarSize = 32

// topBar runs across the top of the window: the account button (whose menu
// holds the application's commands), the Home button, and the application name.
type topBar struct {
	widget *qt.QWidget
	avatar *qt.QToolButton
	home   *qt.QToolButton
	menu   *qt.QMenu
	// account heads the menu with the name of the logged-in user.
	account *qt.QAction
}

func newTopBar() *topBar {
	t := &topBar{widget: qt.NewQWidget2()}

	t.menu = qt.NewQMenu(t.widget)
	t.account = t.menu.AddSection("Not logged in")

	t.avatar = qt.NewQToolButton2()
	iconSize := qt.NewQSize2(avatarSize, avatarSize)
	t.avatar.SetIconSize(iconSize)
	iconSize.Delete()
	t.avatar.SetAutoRaise(true)
	t.avatar.SetMenu(t.menu)
	t.avatar.SetPopupMode(qt.QToolButton__InstantPopup)
	t.avatar.SetToolTip("Account, theme and settings")
	// The picture is the button: no frame around it, no menu arrow beside it.
	t.avatar.SetStyleSheet("QToolButton { border: none; padding: 2px; } " +
		"QToolButton::menu-indicator { image: none; width: 0; }")

	t.home = qt.NewQToolButton2()
	t.refreshIcons()
	homeIconSize := qt.NewQSize2(20, 20)
	t.home.SetIconSize(homeIconSize)
	homeIconSize.Delete()
	t.home.SetText("Home")
	t.home.SetToolButtonStyle(qt.ToolButtonTextBesideIcon)
	t.home.SetToolTip("Home (Alt+Home)")
	t.home.SetCheckable(true)
	t.home.SetStyleSheet(
		"QToolButton { background: palette(button); color: palette(button-text); border: 1px solid palette(mid); " +
			"border-radius: 6px; padding: 4px 12px; font-weight: bold; } " +
			"QToolButton:hover { background: palette(alternate-base); border-color: palette(highlight); } " +
			"QToolButton:checked { background: palette(highlight); color: palette(highlighted-text); " +
			"border-color: palette(highlight); }")

	logo := qt.NewQLabel2()
	logo.SetPixmap(AppIcon().PixmapWithExtent(28))
	name := qt.NewQLabel3("Tenebraefy")
	name.SetStyleSheet("font-size: 14pt; font-weight: bold;")
	center := qt.NewQHBoxLayout2()
	center.AddWidget(logo.QWidget)
	center.AddWidget(name.QWidget)

	// The sides stretch equally, so the name stays centred on the window.
	left := qt.NewQWidget2()
	leftLayout := qt.NewQHBoxLayout2()
	leftLayout.SetContentsMargins(0, 0, 0, 0)
	leftLayout.AddWidget(t.avatar.QWidget)
	leftLayout.AddSpacing(10)
	leftLayout.AddWidget(t.home.QWidget)
	leftLayout.AddStretch()
	left.SetLayout(leftLayout.QLayout)

	layout := qt.NewQHBoxLayout2()
	layout.SetContentsMargins(8, 4, 8, 4)
	layout.AddWidget2(left, 1)
	layout.AddLayout(center.QLayout)
	layout.AddStretchWithStretch(1)
	t.widget.SetLayout(layout.QLayout)

	t.setProfile("", nil)
	return t
}

func (t *topBar) refreshIcons() {
	if ic := uiHighlightCheckedIcon("go-home"); ic != nil && !ic.IsNull() {
		t.home.SetIcon(ic)
	}
}

// setProfile shows the logged-in user: their picture, or without one the
// initial of their name. An empty name means nobody is logged in.
func (t *topBar) setProfile(name string, picture []byte) {
	if name == "" {
		t.account.SetText("Not logged in")
	} else {
		t.account.SetText(name)
	}

	var image *qt.QPixmap
	if picture != nil {
		image = qt.NewQPixmap()
		defer image.Delete()
		if !image.LoadFromDataWithData(picture) {
			image = nil
		}
	}
	dpr := t.widget.DevicePixelRatioF()
	if dpr <= 0 {
		dpr = 1
	}
	icon := qt.NewQIcon2(roundAvatar(image, name, avatarSize, dpr))
	defer icon.Delete()
	t.avatar.SetIcon(icon)
}

// roundAvatar draws picture cropped to a circle, or without one the initial
// of name on a colour picked from it, size logical pixels wide.
func roundAvatar(picture *qt.QPixmap, name string, size int, dpr float64) *qt.QPixmap {
	px := max(int(float64(size)*dpr+0.5), 1)
	img := qt.NewQImage3(px, px, qt.QImage__Format_ARGB32_Premultiplied)
	defer img.Delete()
	img.Fill2(qt.Transparent)

	p := qt.NewQPainter2(img.QPaintDevice)
	defer p.Delete()
	p.SetRenderHint(qt.QPainter__Antialiasing)
	p.SetRenderHint(qt.QPainter__SmoothPixmapTransform)
	circle := qt.NewQPainterPath()
	defer circle.Delete()
	circle.AddEllipse2(0, 0, float64(px), float64(px))
	p.SetClipPath(circle)

	if picture != nil {
		// Fill the circle, cropping the longer side.
		scaled := picture.Scaled3(px, px, qt.KeepAspectRatioByExpanding, qt.SmoothTransformation)
		p.DrawPixmap11((px-scaled.Width())/2, (px-scaled.Height())/2, scaled.Width(), scaled.Height(), scaled)
	} else {
		p.SetPenWithStyle(qt.NoPen)
		brush := qt.NewQBrush3(avatarColor(name))
		p.SetBrush(brush)
		brush.Delete()
		p.DrawEllipse2(0, 0, px, px)

		font := qt.NewQFont()
		font.SetBold(true)
		font.SetPixelSize(max(px/2, 1))
		p.SetFont(font)
		font.Delete()
		penColor := qt.NewQColor2(qt.White)
		p.SetPen(penColor)
		penColor.Delete()
		p.DrawText7(0, 0, px, px, int(qt.AlignCenter), initial(name))
	}
	p.End()

	pixmap := qt.QPixmap_FromImage(img)
	pixmap.SetDevicePixelRatio(dpr)
	return pixmap
}

// roundedSquareCover draws picture cropped into a rounded square card, or a
// colored monogram placeholder when picture is nil.
func roundedSquareCover(picture *qt.QPixmap, name string, size int, dpr float64) *qt.QPixmap {
	px := max(int(float64(size)*dpr+0.5), 1)
	img := qt.NewQImage3(px, px, qt.QImage__Format_ARGB32_Premultiplied)
	defer img.Delete()
	img.Fill2(qt.Transparent)

	p := qt.NewQPainter2(img.QPaintDevice)
	defer p.Delete()
	p.SetRenderHint(qt.QPainter__Antialiasing)
	p.SetRenderHint(qt.QPainter__SmoothPixmapTransform)
	radius := 8.0 * dpr
	clip := qt.NewQPainterPath()
	defer clip.Delete()
	clip.AddRoundedRect2(0, 0, float64(px), float64(px), radius, radius)
	p.SetClipPath(clip)

	if picture != nil {
		scaled := picture.Scaled3(px, px, qt.KeepAspectRatioByExpanding, qt.SmoothTransformation)
		p.DrawPixmap11((px-scaled.Width())/2, (px-scaled.Height())/2, scaled.Width(), scaled.Height(), scaled)
	} else {
		p.SetPenWithStyle(qt.NoPen)
		brush := qt.NewQBrush3(avatarColor(name))
		p.SetBrush(brush)
		brush.Delete()
		p.DrawRect2(0, 0, px, px)

		font := qt.NewQFont()
		font.SetBold(true)
		font.SetPixelSize(max(px/3, 1))
		p.SetFont(font)
		font.Delete()
		penColor := qt.NewQColor2(qt.White)
		p.SetPen(penColor)
		penColor.Delete()
		p.DrawText7(0, 0, px, px, int(qt.AlignCenter), initial(name))
	}
	p.End()

	pixmap := qt.QPixmap_FromImage(img)
	pixmap.SetDevicePixelRatio(dpr)
	return pixmap
}

// initial is the first letter of name, "?" when it has none.
func initial(name string) string {
	for _, r := range name {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return strings.ToUpper(string(r))
		}
	}
	return "?"
}

// avatarColor picks a muted colour from name, the same one every time.
func avatarColor(name string) *qt.QColor {
	if name == "" {
		return qt.QColor_FromRgb2(0x55, 0x55, 0x66)
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(name))
	hue := int(h.Sum32() % 360)
	return qt.QColor_FromHsv(hue, 110, 170)
}
