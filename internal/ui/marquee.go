package ui

import (
	"math"
	"time"
	"unsafe"

	qt "github.com/mappu/miqt/qt6"
)

const (
	// marqueeHoldSeconds pauses at column 0 before each scroll pass so the
	// start of the text is immediately readable.
	marqueeHoldSeconds = 1.6
	// marqueeMinGapCols is the minimum blank LED column gap between the end of
	// the text and the start of the wrapping repeat.
	marqueeMinGapCols = 10
)

// dotPanelConfig configures the geometry and LED styling of a dot-matrix panel.
type dotPanelConfig struct {
	rows          int
	pitch         float64
	dotDiameter   float64
	padX          float64
	padY          float64
	colsPerSecond float64
	ledColorHex   string
}

// dotMarqueeState holds the discrete LED-column scroll state of a dot-matrix
// digital panel (pure Go, unit-testable without Qt).
type dotMarqueeState struct {
	col           int
	accum         float64
	holdRemaining float64
	colsPerSecond float64
}

func newDotMarqueeState(colsPerSecond float64) dotMarqueeState {
	if colsPerSecond <= 0 {
		colsPerSecond = 14
	}
	return dotMarqueeState{
		holdRemaining: marqueeHoldSeconds,
		colsPerSecond: colsPerSecond,
	}
}

func (s *dotMarqueeState) reset() {
	s.col = 0
	s.accum = 0
	s.holdRemaining = marqueeHoldSeconds
}

func dotMarqueeGapCols(visibleCols int) int {
	return max(marqueeMinGapCols, min(20, visibleCols/4))
}

// dotMarqueeCycle returns the total LED-column cycle length before wrapping
// back to column 0. When text fits inside the panel, it rolls completely off
// the left edge and re-enters cleanly from the right edge so only one copy is
// on screen at a time; when text overflows, it loops with a compact blank gap.
func dotMarqueeCycle(textCols, visibleCols int) int {
	if textCols <= visibleCols {
		return visibleCols + textCols
	}
	return textCols + dotMarqueeGapCols(visibleCols)
}

// advance steps the LED column offset by dt seconds. It returns whether
// scrolling is active and whether the integer LED column changed (needing a
// repaint).
func (s *dotMarqueeState) advance(dt float64, textCols, visibleCols int) (active, moved bool) {
	if textCols <= 0 || visibleCols <= 0 {
		wasMoved := s.col != 0
		s.reset()
		return false, wasMoved
	}
	if dt < 0 {
		dt = 0
	} else if dt > 0.15 {
		dt = 0.15
	}

	if s.holdRemaining > 0 {
		s.holdRemaining -= dt
		if s.holdRemaining > 0 {
			return true, false
		}
		dt = -s.holdRemaining
		s.holdRemaining = 0
	}

	if dt <= 0 {
		return true, false
	}

	s.accum += s.colsPerSecond * dt
	steps := int(s.accum)
	if steps <= 0 {
		return true, false
	}
	s.accum -= float64(steps)

	cycle := dotMarqueeCycle(textCols, visibleCols)
	s.col += steps
	if s.col >= cycle {
		s.col = 0
		s.accum = 0
		s.holdRemaining = marqueeHoldSeconds
	}
	return true, true
}

// textMarqueeState holds the smooth pixel-scroll state for a plain rolling
// text label (without any digital panel chrome).
type textMarqueeState struct {
	offset        float64
	holdRemaining float64
	pxPerSecond   float64
}

func newTextMarqueeState(pxPerSecond float64) textMarqueeState {
	if pxPerSecond <= 0 {
		pxPerSecond = 36
	}
	return textMarqueeState{
		holdRemaining: marqueeHoldSeconds,
		pxPerSecond:   pxPerSecond,
	}
}

func (s *textMarqueeState) reset() {
	s.offset = 0
	s.holdRemaining = marqueeHoldSeconds
}

func textMarqueeCycle(textW, viewW float64) float64 {
	if textW <= viewW {
		return viewW + textW
	}
	return textW + max(32.0, viewW/4.0)
}

func (s *textMarqueeState) advance(dt, textW, viewW float64) (active, moved bool) {
	if textW <= 0 || viewW <= 0 {
		wasMoved := s.offset != 0
		s.reset()
		return false, wasMoved
	}
	if dt < 0 {
		dt = 0
	} else if dt > 0.15 {
		dt = 0.15
	}

	if s.holdRemaining > 0 {
		s.holdRemaining -= dt
		if s.holdRemaining > 0 {
			return true, false
		}
		dt = -s.holdRemaining
		s.holdRemaining = 0
	}
	if dt <= 0 {
		return true, false
	}

	prev := s.offset
	cycle := textMarqueeCycle(textW, viewW)
	s.offset += s.pxPerSecond * dt
	if s.offset >= cycle {
		s.offset = 0
		s.holdRemaining = marqueeHoldSeconds
	}
	return true, s.offset != prev
}

// textMarqueeLabel renders plain styled text (transparent background, no bezel
// or LED dots) that smoothly rolls across its bounds even when it fits.
type textMarqueeLabel struct {
	widget   *qt.QWidget
	timer    *qt.QTimer
	font     *qt.QFont
	text     string
	textW    float64
	colorHex string
	state    textMarqueeState
	lastTick time.Time
	paused   bool
}

func newTextMarqueeLabel(text string, pointSize int, bold bool, letterSpacing, pxPerSecond float64, colorHex string) *textMarqueeLabel {
	m := &textMarqueeLabel{
		widget:   qt.NewQWidget2(),
		text:     text,
		colorHex: colorHex,
		state:    newTextMarqueeState(pxPerSecond),
	}

	baseFont := m.widget.Font()
	m.font = qt.NewQFont5(baseFont)
	if pointSize > 0 {
		m.font.SetPointSize(pointSize)
	}
	m.font.SetBold(bold)
	if letterSpacing != 0 {
		m.font.SetLetterSpacing(qt.QFont__AbsoluteSpacing, letterSpacing)
	}

	m.measure()
	m.widget.SetMinimumWidth(1)
	m.widget.SetSizePolicy2(qt.QSizePolicy__Ignored, qt.QSizePolicy__Fixed)
	m.widget.SetToolTip(text)

	m.timer = qt.NewQTimer2(m.widget.QObject)
	m.timer.SetInterval(33)
	m.timer.OnTimeout(m.tick)

	m.widget.OnPaintEvent(func(_ func(*qt.QPaintEvent), _ *qt.QPaintEvent) {
		m.paint()
	})
	m.widget.OnResizeEvent(func(super func(*qt.QResizeEvent), event *qt.QResizeEvent) {
		super(event)
		m.syncTimer()
		m.widget.Update()
	})
	m.widget.OnShowEvent(func(super func(*qt.QShowEvent), event *qt.QShowEvent) {
		super(event)
		m.state.reset()
		m.syncTimer()
		m.widget.Update()
	})
	m.widget.OnHideEvent(func(super func(*qt.QHideEvent), event *qt.QHideEvent) {
		super(event)
		m.timer.Stop()
	})

	return m
}

func (m *textMarqueeLabel) measure() {
	fm := qt.NewQFontMetrics(m.font)
	defer fm.Delete()
	m.textW = float64(fm.HorizontalAdvance(m.text))
	m.widget.SetFixedHeight(max(fm.Height()+2, 14))
}

func (m *textMarqueeLabel) setText(text string) {
	if text == m.text {
		return
	}
	m.text = text
	m.widget.SetToolTip(text)
	m.measure()
	m.state.reset()
	m.syncTimer()
	m.widget.Update()
}

func (m *textMarqueeLabel) setColorHex(hex string) {
	if hex == m.colorHex {
		return
	}
	m.colorHex = hex
	m.widget.Update()
}

func (m *textMarqueeLabel) setPaused(paused bool) {
	if m.paused == paused {
		return
	}
	m.paused = paused
	m.syncTimer()
}

func (m *textMarqueeLabel) canScroll() bool {
	return m.widget.Width() > 0 && m.textW > 0
}

func (m *textMarqueeLabel) syncTimer() {
	shouldRun := !m.paused && m.widget.IsVisible() && m.canScroll()
	if shouldRun {
		if !m.timer.IsActive() {
			m.lastTick = time.Now()
			m.timer.Start2()
		}
		return
	}
	if m.timer.IsActive() {
		m.timer.Stop()
	}
	if !m.canScroll() && m.state.offset != 0 {
		m.state.reset()
		m.widget.Update()
	}
}

func (m *textMarqueeLabel) tick() {
	if m.paused || !m.widget.IsVisible() {
		m.timer.Stop()
		return
	}
	now := time.Now()
	dt := now.Sub(m.lastTick).Seconds()
	m.lastTick = now

	active, moved := m.state.advance(dt, m.textW, float64(m.widget.Width()))
	if !active {
		m.timer.Stop()
	}
	if moved {
		m.widget.Update()
	}
}

func (m *textMarqueeLabel) paint() {
	w := m.widget.Width()
	h := m.widget.Height()
	if w <= 0 || h <= 0 || m.text == "" {
		return
	}

	p := qt.NewQPainter2(m.widget.QPaintDevice)
	defer p.Delete()
	p.SetRenderHint(qt.QPainter__TextAntialiasing)
	p.SetClipRect2(0, 0, w, h)
	p.SetFont(m.font)

	col := qt.NewQColor6(m.colorHex)
	p.SetPen(col)
	col.Delete()

	fm := qt.NewQFontMetrics(m.font)
	baseline := (h + fm.Ascent() - fm.Descent()) / 2
	fm.Delete()

	viewW := float64(w)
	cycle := textMarqueeCycle(m.textW, viewW)
	x1 := -m.state.offset
	p.DrawText3(int(math.Round(x1)), baseline, m.text)
	if x2 := x1 + cycle; x2 < viewW {
		p.DrawText3(int(math.Round(x2)), baseline, m.text)
	}
}

// dotGrid stores a compact 2D boolean matrix of LED pixels in column-major
// order (col*rows + row) so painting visible columns has tight cache locality.
type dotGrid struct {
	rows int
	cols int
	bits []bool
}

func (g dotGrid) at(col, row int) bool {
	if col < 0 || col >= g.cols || row < 0 || row >= g.rows {
		return false
	}
	return g.bits[col*g.rows+row]
}

// marqueeLabel renders text inside a recessed LED dot-matrix digital display
// panel. When text fits, LEDs stay static (0% CPU); when text overflows, the
// glowing dot pattern steps column-by-column across the physical LED grid from
// right to left.
type marqueeLabel struct {
	widget *qt.QWidget
	timer  *qt.QTimer
	cfg    dotPanelConfig

	text  string
	grid  dotGrid
	state dotMarqueeState

	bgCache    *qt.QPixmap
	bgCacheW   int
	bgCacheH   int
	bgCacheDPR float64
	bgCacheHex string

	// ledSprite pre-renders one glowing LED diode (bloom halo + crisp core +
	// specular highlight) at the active DPR so paint() stamps lit dots in a
	// single fast pass with zero per-frame color/brush allocations.
	ledSprite    *qt.QPixmap
	ledSpriteDPR float64
	ledSpriteHex string
	ledSpriteSz  float64

	lastTick time.Time
	paused   bool
}

func newDotPanelLabel(text string, cfg dotPanelConfig) *marqueeLabel {
	m := &marqueeLabel{
		widget: qt.NewQWidget2(),
		cfg:    cfg,
		text:   text,
		state:  newDotMarqueeState(cfg.colsPerSecond),
	}

	height := int(math.Ceil(float64(cfg.rows)*cfg.pitch + cfg.padY*2))
	m.widget.SetMinimumWidth(1)
	m.widget.SetFixedHeight(height)
	m.widget.SetSizePolicy2(qt.QSizePolicy__Ignored, qt.QSizePolicy__Fixed)
	m.widget.SetToolTip(text)
	m.rebuildGrid()

	stepMs := max(25, int(math.Round(1000.0/(cfg.colsPerSecond*2.0))))
	m.timer = qt.NewQTimer2(m.widget.QObject)
	m.timer.SetInterval(stepMs)
	m.timer.OnTimeout(m.tick)

	m.widget.OnPaintEvent(func(_ func(*qt.QPaintEvent), _ *qt.QPaintEvent) {
		m.paint()
	})
	m.widget.OnResizeEvent(func(super func(*qt.QResizeEvent), event *qt.QResizeEvent) {
		super(event)
		m.invalidateBgCache()
		m.syncTimer()
		m.widget.Update()
	})
	m.widget.OnShowEvent(func(super func(*qt.QShowEvent), event *qt.QShowEvent) {
		super(event)
		m.state.reset()
		m.syncTimer()
		m.widget.Update()
	})
	m.widget.OnHideEvent(func(super func(*qt.QHideEvent), event *qt.QHideEvent) {
		super(event)
		m.timer.Stop()
	})

	return m
}

func (m *marqueeLabel) visibleCols() int {
	innerW := float64(m.widget.Width()) - m.cfg.padX*2
	if innerW <= 0 || m.cfg.pitch <= 0 {
		return 0
	}
	return int(math.Floor(innerW / m.cfg.pitch))
}

func (m *marqueeLabel) setText(text string) {
	if text == m.text {
		return
	}
	m.text = text
	m.widget.SetToolTip(text)
	m.rebuildGrid()
	m.state.reset()
	m.syncTimer()
	m.widget.Update()
}

func (m *marqueeLabel) setColorHex(hex string) {
	if hex == m.cfg.ledColorHex {
		return
	}
	m.cfg.ledColorHex = hex
	m.invalidateBgCache()
	m.widget.Update()
}

func (m *marqueeLabel) setPaused(paused bool) {
	if m.paused == paused {
		return
	}
	m.paused = paused
	m.syncTimer()
}

func (m *marqueeLabel) refreshTheme() {
	m.invalidateBgCache()
	m.widget.Update()
}

func (m *marqueeLabel) invalidateBgCache() {
	m.bgCache = nil
	m.ledSprite = nil
}

func (m *marqueeLabel) canScroll() bool {
	return m.visibleCols() > 0 && m.grid.cols > 0
}

func (m *marqueeLabel) syncTimer() {
	shouldRun := !m.paused && m.widget.IsVisible() && m.canScroll()
	if shouldRun {
		if !m.timer.IsActive() {
			m.lastTick = time.Now()
			m.timer.Start2()
		}
		return
	}
	if m.timer.IsActive() {
		m.timer.Stop()
	}
	if !m.canScroll() && m.state.col != 0 {
		m.state.reset()
		m.widget.Update()
	}
}

func (m *marqueeLabel) tick() {
	if m.paused || !m.widget.IsVisible() {
		m.timer.Stop()
		return
	}
	now := time.Now()
	dt := now.Sub(m.lastTick).Seconds()
	m.lastTick = now

	active, moved := m.state.advance(dt, m.grid.cols, m.visibleCols())
	if !active {
		m.timer.Stop()
	}
	if moved {
		m.widget.Update()
	}
}

func (m *marqueeLabel) rebuildGrid() {
	m.grid = buildDotMatrixGrid(m.text, m.cfg.rows, rasterizeUnicodeGlyph)
}

func (m *marqueeLabel) ensureBgCache(w, h int, dpr float64) {
	if m.bgCache != nil && m.bgCacheW == w && m.bgCacheH == h && m.bgCacheDPR == dpr && m.bgCacheHex == m.cfg.ledColorHex {
		return
	}
	m.invalidateBgCache()

	pxW := max(int(math.Round(float64(w)*dpr)), 1)
	pxH := max(int(math.Round(float64(h)*dpr)), 1)
	img := qt.NewQImage3(pxW, pxH, qt.QImage__Format_ARGB32_Premultiplied)
	defer img.Delete()
	img.Fill2(qt.Transparent)

	p := qt.NewQPainter2(img.QPaintDevice)
	defer p.Delete()
	p.SetRenderHint(qt.QPainter__Antialiasing)
	p.Scale(dpr, dpr)

	// Recessed dark glass digital panel bezel.
	bgCol := qt.QColor_FromRgb2(11, 15, 20)
	borderCol := qt.QColor_FromRgb2(36, 46, 58)
	bgBrush := qt.NewQBrush3(bgCol)
	borderPen := qt.NewQPen3(borderCol)
	borderPen.SetWidthF(1.0)
	p.SetBrush(bgBrush)
	p.SetPenWithPen(borderPen)
	bezel := qt.NewQRectF4(0.5, 0.5, float64(w)-1.0, float64(h)-1.0)
	p.DrawRoundedRect(bezel, 5.0, 5.0)
	bezel.Delete()
	borderPen.Delete()
	bgBrush.Delete()

	// Unlit physical LED matrix cells across the entire panel.
	visCols := m.visibleCols()
	if visCols > 0 {
		ledCol := qt.NewQColor6(m.cfg.ledColorHex)
		dimR := min(255, 20+ledCol.Red()/14)
		dimG := min(255, 24+ledCol.Green()/14)
		dimB := min(255, 29+ledCol.Blue()/14)
		ledCol.Delete()

		dimBrush := qt.NewQBrush3(qt.QColor_FromRgb2(dimR, dimG, dimB))
		p.SetPenWithStyle(qt.NoPen)
		p.SetBrush(dimBrush)

		offsetX := m.matrixOriginX(w, visCols)
		offsetY := m.matrixOriginY(h)
		dotInset := (m.cfg.pitch - m.cfg.dotDiameter) / 2.0
		dotRect := qt.NewQRectF4(0, 0, m.cfg.dotDiameter, m.cfg.dotDiameter)
		for c := range visCols {
			x := offsetX + float64(c)*m.cfg.pitch + dotInset
			for r := range m.cfg.rows {
				y := offsetY + float64(r)*m.cfg.pitch + dotInset
				dotRect.MoveTo(x, y)
				p.DrawEllipse(dotRect)
			}
		}
		dotRect.Delete()
		dimBrush.Delete()
	}

	p.End()

	pix := qt.QPixmap_FromImage(img)
	pix.SetDevicePixelRatio(dpr)
	m.bgCache = pix
	m.bgCacheW = w
	m.bgCacheH = h
	m.bgCacheDPR = dpr
	m.bgCacheHex = m.cfg.ledColorHex
}

func (m *marqueeLabel) matrixOriginX(w, visCols int) float64 {
	usedW := float64(visCols) * m.cfg.pitch
	return (float64(w) - usedW) / 2.0
}

func (m *marqueeLabel) matrixOriginY(h int) float64 {
	usedH := float64(m.cfg.rows) * m.cfg.pitch
	return (float64(h) - usedH) / 2.0
}

func (m *marqueeLabel) ensureLEDSprite(dpr float64) {
	if m.ledSprite != nil && m.ledSpriteDPR == dpr && m.ledSpriteHex == m.cfg.ledColorHex {
		return
	}

	dotD := m.cfg.dotDiameter
	glowD := min(m.cfg.pitch*1.45, dotD+1.35)
	hotD := dotD * 0.48
	spriteSz := math.Ceil(glowD) + 1.0
	px := max(int(math.Round(spriteSz*dpr)), 2)

	img := qt.NewQImage3(px, px, qt.QImage__Format_ARGB32_Premultiplied)
	defer img.Delete()
	img.Fill2(qt.Transparent)

	p := qt.NewQPainter2(img.QPaintDevice)
	defer p.Delete()
	p.SetRenderHint(qt.QPainter__Antialiasing)
	p.Scale(dpr, dpr)
	p.SetPenWithStyle(qt.NoPen)

	ledCol := qt.NewQColor6(m.cfg.ledColorHex)
	defer ledCol.Delete()

	drawCenteredDot := func(diameter float64, col *qt.QColor) {
		br := qt.NewQBrush3(col)
		p.SetBrush(br)
		off := (spriteSz - diameter) / 2.0
		r := qt.NewQRectF4(off, off, diameter, diameter)
		p.DrawEllipse(r)
		r.Delete()
		br.Delete()
	}

	glowCol := qt.QColor_FromRgb2(ledCol.Red(), ledCol.Green(), ledCol.Blue())
	glowCol.SetAlpha(58)
	drawCenteredDot(glowD, glowCol)
	drawCenteredDot(dotD, ledCol)

	hotCol := qt.QColor_FromRgb2(
		min(255, ledCol.Red()+110),
		min(255, ledCol.Green()+110),
		min(255, ledCol.Blue()+110),
	)
	hotCol.SetAlpha(135)
	drawCenteredDot(hotD, hotCol)
	p.End()

	pix := qt.QPixmap_FromImage(img)
	pix.SetDevicePixelRatio(dpr)
	m.ledSprite = pix
	m.ledSpriteDPR = dpr
	m.ledSpriteHex = m.cfg.ledColorHex
	m.ledSpriteSz = spriteSz
}

func (m *marqueeLabel) paint() {
	w := m.widget.Width()
	h := m.widget.Height()
	if w <= 0 || h <= 0 {
		return
	}
	dpr := m.widget.DevicePixelRatioF()
	if dpr <= 0 {
		dpr = 1
	}

	m.ensureBgCache(w, h, dpr)

	p := qt.NewQPainter2(m.widget.QPaintDevice)
	defer p.Delete()

	if m.bgCache != nil {
		p.DrawPixmap9(0, 0, m.bgCache)
	}

	visCols := m.visibleCols()
	if visCols <= 0 || m.grid.cols == 0 {
		return
	}

	m.ensureLEDSprite(dpr)
	if m.ledSprite == nil {
		return
	}

	offsetX := m.matrixOriginX(w, visCols)
	offsetY := m.matrixOriginY(h)
	spriteInset := (m.cfg.pitch - m.ledSpriteSz) / 2.0
	cycle := dotMarqueeCycle(m.grid.cols, visCols)

	pt := qt.NewQPointF3(0, 0)
	defer pt.Delete()

	for c := range visCols {
		sc := (c + m.state.col) % cycle
		if sc >= m.grid.cols {
			continue
		}
		x := offsetX + float64(c)*m.cfg.pitch + spriteInset
		base := sc * m.grid.rows
		for r := range m.cfg.rows {
			if !m.grid.bits[base+r] {
				continue
			}
			pt.SetX(x)
			pt.SetY(offsetY + float64(r)*m.cfg.pitch + spriteInset)
			p.DrawPixmap7(pt, m.ledSprite)
		}
	}
}

// buildDotMatrixGrid converts text into a crisp LED dot matrix. Printable ASCII
// and common audio separators use hand-tuned pixel glyphs; any non-ASCII glyph
// (accented Latin, CJK, Cyrillic, symbols) falls back to fallbackGlyph so full
// Unicode track titles always render cleanly.
func buildDotMatrixGrid(text string, rows int, fallbackGlyph func(r rune, rows int) (width int, cols []uint16)) dotGrid {
	if rows <= 0 || text == "" {
		return dotGrid{rows: rows}
	}

	var rawCols []uint16
	for idx, r := range text {
		if idx > 0 {
			// 1-dot kerning gap between glyphs.
			rawCols = append(rawCols, 0)
		}
		if g, ok := ledGlyphs[r]; ok {
			rawCols = append(rawCols, glyphColsForRows(g, rows)...)
			continue
		}
		if fallbackGlyph != nil {
			if w, cols := fallbackGlyph(r, rows); w > 0 && len(cols) > 0 {
				rawCols = append(rawCols, cols...)
				continue
			}
		}
		rawCols = append(rawCols, glyphColsForRows(ledGlyphs['?'], rows)...)
	}

	// Trim any trailing empty space while preserving intentional single spaces.
	grid := dotGrid{
		rows: rows,
		cols: len(rawCols),
		bits: make([]bool, len(rawCols)*rows),
	}
	for c, mask := range rawCols {
		base := c * rows
		for row := range rows {
			if (mask & (1 << row)) != 0 {
				grid.bits[base+row] = true
			}
		}
	}
	return grid
}

// glyphColsForRows adapts a glyph to target rows (clamping descender rows 7..8
// when the panel has only 7 rows).
func glyphColsForRows(g ledGlyph, rows int) []uint16 {
	if rows >= 9 {
		return g.cols
	}
	mask := uint16((1 << rows) - 1)
	out := make([]uint16, len(g.cols))
	for i, c := range g.cols {
		out[i] = c & mask
	}
	return out
}

// rasterizeUnicodeGlyph renders a single non-ASCII Unicode rune into a compact
// column-bitmask slice using Qt's font engine so accented Latin, Japanese,
// Korean, Cyrillic, etc. all appear cleanly as LED dots.
func rasterizeUnicodeGlyph(r rune, rows int) (int, []uint16) {
	s := string(r)
	f := qt.NewQFont()
	defer f.Delete()
	f.SetPixelSize(max(rows-1, 6))
	f.SetBold(false)

	fm := qt.NewQFontMetrics(f)
	defer fm.Delete()
	adv := fm.HorizontalAdvance(s)
	w := max(adv, 4)
	if w > 16 {
		w = 16
	}

	img := qt.NewQImage3(w, rows, qt.QImage__Format_Grayscale8)
	defer img.Delete()
	img.Fill2(qt.Black)

	p := qt.NewQPainter2(img.QPaintDevice)
	p.SetRenderHint2(qt.QPainter__TextAntialiasing, true)
	p.SetFont(f)
	white := qt.NewQColor2(qt.White)
	p.SetPen(white)
	white.Delete()
	baseline := min(rows-1, fm.Ascent())
	if rows >= 9 {
		baseline = min(rows-2, fm.Ascent())
	}
	p.DrawText3(0, baseline, s)
	p.End()
	p.Delete()

	stride := int(img.BytesPerLine())
	bitsPtr := img.ConstBits()
	if bitsPtr == nil || stride <= 0 {
		return 0, nil
	}
	buf := unsafe.Slice(bitsPtr, stride*rows)

	cols := make([]uint16, w)
	firstCol, lastCol := w, -1
	for c := range w {
		var mask uint16
		for row := range rows {
			if buf[row*stride+c] >= 96 {
				mask |= 1 << row
			}
		}
		cols[c] = mask
		if mask != 0 {
			if c < firstCol {
				firstCol = c
			}
			if c > lastCol {
				lastCol = c
			}
		}
	}
	if lastCol < firstCol {
		return 3, []uint16{0, 0, 0}
	}
	trimmed := cols[firstCol : lastCol+1]
	return len(trimmed), trimmed
}

type ledGlyph struct {
	cols []uint16 // bit 0 = top row, bit 6 = baseline, bits 7..8 = descenders
}

// Hand-tuned proportional 5x7 (+2 descender rows) LED dot-matrix font.
var ledGlyphs = map[rune]ledGlyph{
	' ':  {cols: []uint16{0x00, 0x00, 0x00}},
	'!':  {cols: []uint16{0x5F}},
	'"':  {cols: []uint16{0x07, 0x00, 0x07}},
	'#':  {cols: []uint16{0x14, 0x7F, 0x14, 0x7F, 0x14}},
	'$':  {cols: []uint16{0x24, 0x2A, 0x7F, 0x2A, 0x12}},
	'%':  {cols: []uint16{0x23, 0x13, 0x08, 0x64, 0x62}},
	'&':  {cols: []uint16{0x36, 0x49, 0x55, 0x22, 0x50}},
	'\'': {cols: []uint16{0x07}},
	'(':  {cols: []uint16{0x1C, 0x22, 0x41}},
	')':  {cols: []uint16{0x41, 0x22, 0x1C}},
	'*':  {cols: []uint16{0x14, 0x08, 0x3E, 0x08, 0x14}},
	'+':  {cols: []uint16{0x08, 0x08, 0x3E, 0x08, 0x08}},
	',':  {cols: []uint16{0xA0, 0x60}},
	'-':  {cols: []uint16{0x08, 0x08, 0x08, 0x08}},
	'–':  {cols: []uint16{0x08, 0x08, 0x08, 0x08}},
	'—':  {cols: []uint16{0x08, 0x08, 0x08, 0x08, 0x08}},
	'.':  {cols: []uint16{0x60, 0x60}},
	'·':  {cols: []uint16{0x00, 0x18, 0x18, 0x00}},
	'•':  {cols: []uint16{0x00, 0x18, 0x18, 0x00}},
	'…':  {cols: []uint16{0x40, 0x00, 0x40, 0x00, 0x40}},
	'/':  {cols: []uint16{0x20, 0x10, 0x08, 0x04, 0x02}},
	'0':  {cols: []uint16{0x3E, 0x51, 0x49, 0x45, 0x3E}},
	'1':  {cols: []uint16{0x42, 0x7F, 0x40}},
	'2':  {cols: []uint16{0x42, 0x61, 0x51, 0x49, 0x46}},
	'3':  {cols: []uint16{0x21, 0x41, 0x45, 0x4B, 0x31}},
	'4':  {cols: []uint16{0x18, 0x14, 0x12, 0x7F, 0x10}},
	'5':  {cols: []uint16{0x27, 0x45, 0x45, 0x45, 0x39}},
	'6':  {cols: []uint16{0x3C, 0x4A, 0x49, 0x49, 0x30}},
	'7':  {cols: []uint16{0x01, 0x71, 0x09, 0x05, 0x03}},
	'8':  {cols: []uint16{0x36, 0x49, 0x49, 0x49, 0x36}},
	'9':  {cols: []uint16{0x06, 0x49, 0x49, 0x29, 0x1E}},
	':':  {cols: []uint16{0x36, 0x36}},
	';':  {cols: []uint16{0xAC, 0x6C}},
	'<':  {cols: []uint16{0x08, 0x14, 0x22, 0x41}},
	'=':  {cols: []uint16{0x14, 0x14, 0x14, 0x14}},
	'>':  {cols: []uint16{0x41, 0x22, 0x14, 0x08}},
	'?':  {cols: []uint16{0x02, 0x01, 0x51, 0x09, 0x06}},
	'@':  {cols: []uint16{0x3E, 0x41, 0x5D, 0x55, 0x1E}},
	'A':  {cols: []uint16{0x7E, 0x11, 0x11, 0x11, 0x7E}},
	'B':  {cols: []uint16{0x7F, 0x49, 0x49, 0x49, 0x36}},
	'C':  {cols: []uint16{0x3E, 0x41, 0x41, 0x41, 0x22}},
	'D':  {cols: []uint16{0x7F, 0x41, 0x41, 0x22, 0x1C}},
	'E':  {cols: []uint16{0x7F, 0x49, 0x49, 0x49, 0x41}},
	'F':  {cols: []uint16{0x7F, 0x09, 0x09, 0x09, 0x01}},
	'G':  {cols: []uint16{0x3E, 0x41, 0x49, 0x49, 0x3A}},
	'H':  {cols: []uint16{0x7F, 0x08, 0x08, 0x08, 0x7F}},
	'I':  {cols: []uint16{0x41, 0x7F, 0x41}},
	'J':  {cols: []uint16{0x20, 0x40, 0x41, 0x3F, 0x01}},
	'K':  {cols: []uint16{0x7F, 0x08, 0x14, 0x22, 0x41}},
	'L':  {cols: []uint16{0x7F, 0x40, 0x40, 0x40, 0x40}},
	'M':  {cols: []uint16{0x7F, 0x02, 0x0C, 0x02, 0x7F}},
	'N':  {cols: []uint16{0x7F, 0x04, 0x08, 0x10, 0x7F}},
	'O':  {cols: []uint16{0x3E, 0x41, 0x41, 0x41, 0x3E}},
	'P':  {cols: []uint16{0x7F, 0x09, 0x09, 0x09, 0x06}},
	'Q':  {cols: []uint16{0x3E, 0x41, 0x51, 0x21, 0x5E}},
	'R':  {cols: []uint16{0x7F, 0x09, 0x19, 0x29, 0x46}},
	'S':  {cols: []uint16{0x46, 0x49, 0x49, 0x49, 0x31}},
	'T':  {cols: []uint16{0x01, 0x01, 0x7F, 0x01, 0x01}},
	'U':  {cols: []uint16{0x3F, 0x40, 0x40, 0x40, 0x3F}},
	'V':  {cols: []uint16{0x1F, 0x20, 0x40, 0x20, 0x1F}},
	'W':  {cols: []uint16{0x3F, 0x40, 0x38, 0x40, 0x3F}},
	'X':  {cols: []uint16{0x63, 0x14, 0x08, 0x14, 0x63}},
	'Y':  {cols: []uint16{0x07, 0x08, 0x70, 0x08, 0x07}},
	'Z':  {cols: []uint16{0x61, 0x51, 0x49, 0x45, 0x43}},
	'[':  {cols: []uint16{0x7F, 0x41, 0x41}},
	'\\': {cols: []uint16{0x02, 0x04, 0x08, 0x10, 0x20}},
	']':  {cols: []uint16{0x41, 0x41, 0x7F}},
	'^':  {cols: []uint16{0x04, 0x02, 0x01, 0x02, 0x04}},
	'_':  {cols: []uint16{0x40, 0x40, 0x40, 0x40, 0x40}},
	'`':  {cols: []uint16{0x01, 0x02}},
	'a':  {cols: []uint16{0x20, 0x54, 0x54, 0x54, 0x78}},
	'b':  {cols: []uint16{0x7F, 0x48, 0x44, 0x44, 0x38}},
	'c':  {cols: []uint16{0x38, 0x44, 0x44, 0x44, 0x20}},
	'd':  {cols: []uint16{0x38, 0x44, 0x44, 0x48, 0x7F}},
	'e':  {cols: []uint16{0x38, 0x54, 0x54, 0x54, 0x18}},
	'f':  {cols: []uint16{0x08, 0x7E, 0x09, 0x01, 0x02}},
	'g':  {cols: []uint16{0x38, 0x144, 0x144, 0x144, 0xFC}},
	'h':  {cols: []uint16{0x7F, 0x08, 0x04, 0x04, 0x78}},
	'i':  {cols: []uint16{0x44, 0x7D, 0x40}},
	'j':  {cols: []uint16{0x80, 0x100, 0x104, 0xFD}},
	'k':  {cols: []uint16{0x7F, 0x10, 0x28, 0x44}},
	'l':  {cols: []uint16{0x41, 0x7F, 0x40}},
	'm':  {cols: []uint16{0x7C, 0x04, 0x18, 0x04, 0x78}},
	'n':  {cols: []uint16{0x7C, 0x08, 0x04, 0x04, 0x78}},
	'o':  {cols: []uint16{0x38, 0x44, 0x44, 0x44, 0x38}},
	'p':  {cols: []uint16{0x1FC, 0x44, 0x44, 0x44, 0x38}},
	'q':  {cols: []uint16{0x38, 0x44, 0x44, 0x44, 0x1FC}},
	'r':  {cols: []uint16{0x7C, 0x08, 0x04, 0x04, 0x08}},
	's':  {cols: []uint16{0x48, 0x54, 0x54, 0x54, 0x20}},
	't':  {cols: []uint16{0x04, 0x3F, 0x44, 0x40}},
	'u':  {cols: []uint16{0x3C, 0x40, 0x40, 0x20, 0x7C}},
	'v':  {cols: []uint16{0x1C, 0x20, 0x40, 0x20, 0x1C}},
	'w':  {cols: []uint16{0x3C, 0x40, 0x30, 0x40, 0x3C}},
	'x':  {cols: []uint16{0x44, 0x28, 0x10, 0x28, 0x44}},
	'y':  {cols: []uint16{0x13C, 0x140, 0x140, 0x120, 0xFC}},
	'z':  {cols: []uint16{0x44, 0x64, 0x54, 0x4C, 0x44}},
	'{':  {cols: []uint16{0x08, 0x36, 0x41}},
	'|':  {cols: []uint16{0x7F}},
	'}':  {cols: []uint16{0x41, 0x36, 0x08}},
	'~':  {cols: []uint16{0x08, 0x04, 0x08, 0x10, 0x08}},
}
