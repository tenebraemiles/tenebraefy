package ui

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/devgianlu/go-librespot/player"
	qt "github.com/mappu/miqt/qt6"

	"github.com/tenebraemiles/tenebraefy/internal/kf6"
	"github.com/tenebraemiles/tenebraefy/internal/settings"
)

type eqBuiltinPreset struct {
	name   string
	preamp float64
	bands  [settings.EqualizerBands]float64
}

// builtinEQPresets holds curated 10-band studio curves (32 Hz .. 16 kHz) with
// gentle negative preamps on boosted curves to maximize clean headroom.
var builtinEQPresets = []eqBuiltinPreset{
	{"Flat", 0, [10]float64{0, 0, 0, 0, 0, 0, 0, 0, 0, 0}},
	{"Acoustic", -1.0, [10]float64{3.5, 3.0, 2.0, 1.0, 1.5, 1.5, 2.5, 3.0, 2.5, 1.5}},
	{"Bass Boost", -3.0, [10]float64{6.5, 5.5, 4.0, 2.0, 0.5, 0, 0, 0.5, 1.0, 1.0}},
	{"Bass Reducer", 0, [10]float64{-6.0, -5.0, -3.5, -2.0, -0.5, 0, 0.5, 1.0, 1.0, 1.0}},
	{"Classical", -1.5, [10]float64{3.0, 2.5, 1.5, 0.5, -0.5, -0.5, 0.5, 2.0, 3.0, 3.5}},
	{"Dance", -2.5, [10]float64{5.0, 6.0, 4.0, 1.0, 0, 1.5, 3.5, 4.0, 3.5, 2.0}},
	{"Deep", -2.5, [10]float64{5.5, 4.5, 3.0, 1.5, 0.5, -1.0, -2.0, -1.5, 0.5, 1.5}},
	{"Electronic", -2.5, [10]float64{5.0, 4.5, 2.0, 0, -1.5, 1.5, 2.5, 3.5, 4.5, 4.0}},
	{"Hip-Hop", -2.5, [10]float64{5.5, 5.0, 2.5, 1.0, -1.0, -0.5, 1.5, 1.0, 2.5, 3.0}},
	{"Jazz", -1.5, [10]float64{2.5, 2.0, 1.5, 2.0, -1.0, -1.0, 0.5, 1.5, 2.5, 3.0}},
	{"Loudness", -3.0, [10]float64{5.5, 4.5, 1.5, 0, -1.5, -1.0, 0.5, 2.5, 4.5, 5.0}},
	{"Pop", -1.5, [10]float64{-1.0, 1.5, 3.5, 4.0, 2.5, 0, -1.0, 1.0, 2.5, 3.0}},
	{"Rock", -2.0, [10]float64{4.5, 3.5, 2.0, 0.5, -1.0, -0.5, 1.5, 3.0, 4.0, 4.5}},
	{"Vocal Booster", -1.5, [10]float64{-2.0, -1.5, -0.5, 1.5, 3.5, 4.5, 4.0, 2.5, 1.0, 0}},
}

var eqBandLabels = [settings.EqualizerBands]string{
	"32", "64", "125", "250", "500", "1k", "2k", "4k", "8k", "16k",
}

const eqCustomPresetName = "Custom"

// equalizerDialog is a non-modal, live-updating 10-band studio equalizer with
// frequency response graph, presets, preamp, and instant DSP updates.
type equalizerDialog struct {
	w *Window

	dlg           *qt.QDialog
	enableCheck   *qt.QCheckBox
	presetCombo   *qt.QComboBox
	savePresetBtn *qt.QPushButton
	delPresetBtn  *qt.QPushButton
	resetBtn      *qt.QPushButton
	graphLabel    *qt.QLabel
	preampSlider  *qt.QSlider
	preampVal     *qt.QLabel
	bandSliders   [settings.EqualizerBands]*qt.QSlider
	bandVals      [settings.EqualizerBands]*qt.QLabel

	saveTimer *qt.QTimer
	state     settings.EqualizerSettings
	updating  bool
}

func newEqualizerDialog(w *Window, initial settings.EqualizerSettings) *equalizerDialog {
	eq := &equalizerDialog{
		w:     w,
		state: cloneEQSettings(initial),
	}
	if eq.state.Preset == "" {
		eq.state.Preset = "Flat"
	}

	eq.dlg = qt.NewQDialog(w.window.QWidget)
	eq.dlg.SetWindowTitle("Equalizer — Tenebraefy")
	eq.dlg.SetMinimumSize2(660, 420)

	// --- Top toolbar: Enable toggle + Presets + Save / Delete / Reset ---
	eq.enableCheck = qt.NewQCheckBox3("Enable Equalizer")
	eq.enableCheck.SetStyleSheet("font-weight: bold;")
	eq.enableCheck.OnToggled(func(checked bool) {
		if eq.updating {
			return
		}
		eq.state.Enabled = checked
		eq.applyLive(true)
	})

	presetLabel := qt.NewQLabel3("Preset:")
	eq.presetCombo = qt.NewQComboBox2()
	eq.presetCombo.SetMinimumWidth(160)
	eq.presetCombo.OnCurrentIndexChanged(func(int) {
		if eq.updating {
			return
		}
		eq.selectPreset(eq.presetCombo.CurrentText())
	})

	eq.savePresetBtn = qt.NewQPushButton3("Save…")
	eq.savePresetBtn.SetToolTip("Save current curve as a custom preset")
	eq.savePresetBtn.OnClicked(eq.saveCustomPreset)

	eq.delPresetBtn = qt.NewQPushButton3("Delete")
	eq.delPresetBtn.SetToolTip("Delete selected custom preset")
	eq.delPresetBtn.OnClicked(eq.deleteCustomPreset)

	eq.resetBtn = qt.NewQPushButton3("Reset")
	eq.resetBtn.SetToolTip("Reset preamp and all bands to 0.0 dB (Flat)")
	eq.resetBtn.OnClicked(func() { eq.selectPreset("Flat") })

	topRow := qt.NewQHBoxLayout2()
	topRow.SetContentsMargins(0, 0, 0, 0)
	topRow.SetSpacing(8)
	topRow.AddWidget(eq.enableCheck.QWidget)
	topRow.AddStretch()
	topRow.AddWidget(presetLabel.QWidget)
	topRow.AddWidget(eq.presetCombo.QWidget)
	topRow.AddWidget(eq.savePresetBtn.QWidget)
	topRow.AddWidget(eq.delPresetBtn.QWidget)
	topRow.AddWidget(eq.resetBtn.QWidget)

	// --- Live Frequency Response Graph ---
	eq.graphLabel = qt.NewQLabel2()
	eq.graphLabel.SetFixedHeight(130)
	eq.graphLabel.SetMinimumWidth(560)
	eq.graphLabel.SetAlignment(qt.AlignCenter)
	eq.graphLabel.OnResizeEvent(func(super func(*qt.QResizeEvent), event *qt.QResizeEvent) {
		super(event)
		eq.redrawGraph()
	})

	// --- Sliders row (Preamp | 10 ISO Octave Bands) ---
	slidersRow := qt.NewQHBoxLayout2()
	slidersRow.SetContentsMargins(4, 4, 4, 4)
	slidersRow.SetSpacing(8)

	// Scale labels on the far left (+12 / 0 / -12 dB).
	scaleCol := qt.NewQVBoxLayout2()
	scaleCol.SetContentsMargins(0, 18, 4, 18)
	topScale := qt.NewQLabel3("+12 dB")
	midScale := qt.NewQLabel3("0 dB")
	botScale := qt.NewQLabel3("-12 dB")
	for _, lbl := range []*qt.QLabel{topScale, midScale, botScale} {
		lbl.SetStyleSheet("color: palette(placeholder-text); font-size: 8pt;")
		lbl.SetAlignment(qt.AlignRight | qt.AlignVCenter)
	}
	scaleCol.AddWidget(topScale.QWidget)
	scaleCol.AddStretch()
	scaleCol.AddWidget(midScale.QWidget)
	scaleCol.AddStretch()
	scaleCol.AddWidget(botScale.QWidget)
	slidersRow.AddLayout(scaleCol.QLayout)

	// Preamp column.
	eq.preampSlider, eq.preampVal = eq.makeSliderColumn("Preamp", "Master pre-amplification (-12 to +12 dB)", func(db float64) {
		if eq.updating {
			return
		}
		eq.state.Preamp = db
		eq.markCustomIfModified()
		eq.applyLive(true)
	}, slidersRow)

	sep := qt.NewQFrame2()
	sep.SetFrameShape(qt.QFrame__VLine)
	sep.SetFrameShadow(qt.QFrame__Sunken)
	slidersRow.AddWidget(sep.QWidget)

	// 10 ISO octave band columns.
	for i := 0; i < settings.EqualizerBands; i++ {
		idx := i
		tip := fmt.Sprintf("%s Hz band (-12 to +12 dB)", eqBandLabels[idx])
		eq.bandSliders[idx], eq.bandVals[idx] = eq.makeSliderColumn(eqBandLabels[idx], tip, func(db float64) {
			if eq.updating {
				return
			}
			eq.state.Bands[idx] = db
			eq.markCustomIfModified()
			eq.applyLive(true)
		}, slidersRow)
	}

	// --- Footer ---
	note := qt.NewQLabel3("Real-time 10-band biquad DSP with soft-knee clipping guard — changes apply immediately.")
	note.SetStyleSheet("color: palette(placeholder-text); font-size: 8.5pt;")
	note.SetWordWrap(true)

	closeBtn := qt.NewQPushButton3("Close")
	closeBtn.OnClicked(func() { eq.dlg.Hide() })

	footerRow := qt.NewQHBoxLayout2()
	footerRow.SetContentsMargins(0, 0, 0, 0)
	footerRow.AddWidget2(note.QWidget, 1)
	footerRow.AddWidget(closeBtn.QWidget)

	root := qt.NewQVBoxLayout2()
	root.SetContentsMargins(14, 14, 14, 14)
	root.SetSpacing(10)
	root.AddLayout(topRow.QLayout)
	root.AddWidget(eq.graphLabel.QWidget)
	root.AddLayout2(slidersRow.QLayout, 1)
	root.AddLayout(footerRow.QLayout)
	eq.dlg.SetLayout(root.QLayout)

	eq.saveTimer = qt.NewQTimer2(eq.dlg.QObject)
	eq.saveTimer.SetSingleShot(true)
	eq.saveTimer.OnTimeout(eq.persist)

	eq.populatePresets()
	eq.syncControlsFromState()
	eq.redrawGraph()
	return eq
}

func (eq *equalizerDialog) makeSliderColumn(label, tip string, onChange func(db float64), parent *qt.QHBoxLayout) (*qt.QSlider, *qt.QLabel) {
	valLbl := qt.NewQLabel3("0.0")
	valLbl.SetAlignment(qt.AlignCenter)
	valLbl.SetMinimumWidth(38)
	valLbl.SetStyleSheet("font-size: 8.5pt; color: palette(placeholder-text);")

	slider := qt.NewQSlider3(qt.Vertical)
	slider.SetRange(-24, 24) // 0.5 dB steps from -12.0 to +12.0 dB
	slider.SetSingleStep(1)
	slider.SetPageStep(4)
	slider.SetTickPosition(qt.QSlider__TicksBothSides)
	slider.SetTickInterval(6) // tick every 3.0 dB
	slider.SetMinimumHeight(150)
	slider.SetToolTip(tip)
	slider.OnValueChanged(func(v int) {
		db := float64(v) / 2.0
		valLbl.SetText(formatEQDB(db))
		onChange(db)
	})

	freqLbl := qt.NewQLabel3(label)
	freqLbl.SetAlignment(qt.AlignCenter)
	freqLbl.SetStyleSheet("font-size: 8.5pt; font-weight: bold;")

	col := qt.NewQVBoxLayout2()
	col.SetContentsMargins(0, 0, 0, 0)
	col.SetSpacing(4)
	col.AddWidget(valLbl.QWidget)
	col.AddWidget3(slider.QWidget, 1, qt.AlignHCenter)
	col.AddWidget(freqLbl.QWidget)
	parent.AddLayout2(col.QLayout, 1)

	return slider, valLbl
}

func (eq *equalizerDialog) show() {
	eq.redrawGraph()
	eq.dlg.Show()
	kf6.SyncWindowTitleBar(eq.dlg.QWidget)
	eq.dlg.Raise()
	eq.dlg.ActivateWindow()
}

func (eq *equalizerDialog) isEnabled() bool {
	return eq != nil && eq.state.Enabled
}

func (eq *equalizerDialog) playerConfig() player.EqualizerConfig {
	return eqSettingsToPlayerConfig(eq.state)
}

func eqSettingsToPlayerConfig(s settings.EqualizerSettings) player.EqualizerConfig {
	return player.EqualizerConfig{
		Enabled: s.Enabled,
		Preamp:  s.Preamp,
		Bands:   s.Bands,
	}
}

func cloneEQSettings(s settings.EqualizerSettings) settings.EqualizerSettings {
	cp := s
	if len(s.CustomPresets) > 0 {
		cp.CustomPresets = make(map[string]settings.EqualizerPreset, len(s.CustomPresets))
		for k, v := range s.CustomPresets {
			cp.CustomPresets[k] = v
		}
	}
	return cp
}

func (eq *equalizerDialog) populatePresets() {
	eq.updating = true
	defer func() { eq.updating = false }()

	eq.presetCombo.Clear()
	for _, p := range builtinEQPresets {
		eq.presetCombo.AddItem(p.name)
	}
	if len(eq.state.CustomPresets) > 0 {
		names := make([]string, 0, len(eq.state.CustomPresets))
		for name := range eq.state.CustomPresets {
			names = append(names, name)
		}
		slices.Sort(names)
		for _, name := range names {
			eq.presetCombo.AddItem(name)
		}
	}
	if eq.state.Preset == eqCustomPresetName {
		eq.presetCombo.AddItem(eqCustomPresetName)
	}
	if idx := eq.presetCombo.FindText(eq.state.Preset); idx >= 0 {
		eq.presetCombo.SetCurrentIndex(idx)
	}
	eq.updateDeleteButton()
}

func (eq *equalizerDialog) updateDeleteButton() {
	_, isCustom := eq.state.CustomPresets[eq.state.Preset]
	eq.delPresetBtn.SetEnabled(isCustom)
}

func (eq *equalizerDialog) syncControlsFromState() {
	eq.updating = true
	defer func() { eq.updating = false }()

	eq.enableCheck.SetChecked(eq.state.Enabled)
	eq.preampSlider.SetValue(int(math.Round(eq.state.Preamp * 2)))
	eq.preampVal.SetText(formatEQDB(eq.state.Preamp))
	for i := 0; i < settings.EqualizerBands; i++ {
		eq.bandSliders[i].SetValue(int(math.Round(eq.state.Bands[i] * 2)))
		eq.bandVals[i].SetText(formatEQDB(eq.state.Bands[i]))
	}
	if idx := eq.presetCombo.FindText(eq.state.Preset); idx >= 0 {
		eq.presetCombo.SetCurrentIndex(idx)
	}
	eq.updateDeleteButton()
}

func (eq *equalizerDialog) selectPreset(name string) {
	if name == "" || name == eqCustomPresetName {
		return
	}
	for _, p := range builtinEQPresets {
		if p.name == name {
			eq.state.Preset = p.name
			eq.state.Preamp = p.preamp
			eq.state.Bands = p.bands
			eq.populatePresets()
			eq.syncControlsFromState()
			eq.applyLive(true)
			return
		}
	}
	if p, ok := eq.state.CustomPresets[name]; ok {
		eq.state.Preset = name
		eq.state.Preamp = p.Preamp
		eq.state.Bands = p.Bands
		eq.populatePresets()
		eq.syncControlsFromState()
		eq.applyLive(true)
	}
}

func (eq *equalizerDialog) markCustomIfModified() {
	if eq.state.Preset != eqCustomPresetName {
		eq.state.Preset = eqCustomPresetName
		eq.populatePresets()
	}
}

func (eq *equalizerDialog) saveCustomPreset() {
	var ok bool
	suggested := ""
	if _, isCustom := eq.state.CustomPresets[eq.state.Preset]; isCustom {
		suggested = eq.state.Preset
	}
	name := strings.TrimSpace(qt.QInputDialog_GetText4(
		eq.dlg.QWidget,
		"Save Equalizer Preset",
		"Preset name:",
		qt.QLineEdit__Normal,
		suggested,
		&ok,
	))
	if !ok || name == "" || strings.EqualFold(name, eqCustomPresetName) {
		return
	}
	for _, b := range builtinEQPresets {
		if strings.EqualFold(b.name, name) {
			return
		}
	}
	if eq.state.CustomPresets == nil {
		eq.state.CustomPresets = make(map[string]settings.EqualizerPreset)
	}
	eq.state.CustomPresets[name] = settings.EqualizerPreset{
		Preamp: eq.state.Preamp,
		Bands:  eq.state.Bands,
	}
	eq.state.Preset = name
	eq.populatePresets()
	eq.syncControlsFromState()
	eq.persist()
}

func (eq *equalizerDialog) deleteCustomPreset() {
	if _, ok := eq.state.CustomPresets[eq.state.Preset]; !ok {
		return
	}
	delete(eq.state.CustomPresets, eq.state.Preset)
	eq.state.Preset = eqCustomPresetName
	eq.populatePresets()
	eq.syncControlsFromState()
	eq.persist()
}

func (eq *equalizerDialog) applyLive(scheduleSave bool) {
	if eq.w.engine != nil {
		eq.w.engine.SetEqualizer(eq.playerConfig())
	}
	if eq.w.np != nil && eq.w.np.eq != nil {
		eq.w.np.eq.SetChecked(eq.state.Enabled)
	}
	eq.redrawGraph()
	if scheduleSave {
		eq.saveTimer.Start(250)
	}
}

func (eq *equalizerDialog) persist() {
	eq.saveTimer.Stop()
	prefs, err := settings.Load(eq.w.configDir)
	if err != nil {
		return
	}
	prefs.Equalizer = cloneEQSettings(eq.state)
	if err := settings.Save(eq.w.configDir, prefs); err != nil {
		eq.w.log.Warn("saving equalizer settings", "error", err)
	}
}

func (eq *equalizerDialog) refreshTheme() {
	eq.redrawGraph()
}

func (eq *equalizerDialog) redrawGraph() {
	if eq.graphLabel == nil {
		return
	}
	w := eq.graphLabel.Width()
	h := eq.graphLabel.Height()
	if w < 100 {
		w = 560
	}
	if h < 60 {
		h = 130
	}
	dpr := eq.graphLabel.DevicePixelRatioF()
	if dpr <= 0 {
		dpr = 1
	}
	pxW := max(int(float64(w)*dpr+0.5), 1)
	pxH := max(int(float64(h)*dpr+0.5), 1)

	img := qt.NewQImage3(pxW, pxH, qt.QImage__Format_ARGB32_Premultiplied)
	defer img.Delete()
	img.Fill2(qt.Transparent)

	p := qt.NewQPainter2(img.QPaintDevice)
	defer p.Delete()
	p.SetRenderHint(qt.QPainter__Antialiasing)
	p.Scale(dpr, dpr)

	pal := qt.QApplication_Palette(nil)
	if pal == nil {
		pal = eq.dlg.Palette()
	}
	bg := pal.ColorWithCr(qt.QPalette__Base)
	dark := bg.Lightness() < 128
	border := pal.ColorWithCr(qt.QPalette__Mid)
	accent := pal.ColorWithCr(qt.QPalette__Highlight)
	if !eq.state.Enabled {
		accent = pal.ColorWithCr(qt.QPalette__PlaceholderText)
	}

	fw, fh := float64(w), float64(h)
	padL, padR, padT, padB := 10.0, 10.0, 10.0, 10.0
	plotW := fw - padL - padR
	plotH := fh - padT - padB

	// Rounded card background.
	bgPath := qt.NewQPainterPath()
	bgPath.AddRoundedRect2(0.5, 0.5, fw-1, fh-1, 6, 6)
	bgBrush := qt.NewQBrush3(bg)
	borderPen := qt.NewQPen3(border)
	borderPen.SetWidthF(1)
	p.SetBrush(bgBrush)
	p.SetPenWithPen(borderPen)
	p.DrawPath(bgPath)
	bgBrush.Delete()
	borderPen.Delete()
	bgPath.Delete()

	minLog := math.Log10(20.0)
	maxLog := math.Log10(20000.0)
	freqToX := func(f float64) float64 {
		return padL + (math.Log10(f)-minLog)/(maxLog-minLog)*plotW
	}
	dbToY := func(db float64) float64 {
		clamped := max(-15.0, min(15.0, db))
		return padT + (15.0-clamped)/30.0*plotH
	}

	// Subtle grid lines.
	gridAlpha := 36
	if !dark {
		gridAlpha = 45
	}
	gridColor := qt.QColor_FromRgb3(border.Red(), border.Green(), border.Blue(), gridAlpha)
	gridPen := qt.NewQPen3(gridColor)
	gridPen.SetWidthF(1)
	p.SetPenWithPen(gridPen)
	noBrush := qt.NewQBrush2(qt.NoBrush)
	p.SetBrush(noBrush)

	gridPath := qt.NewQPainterPath()
	for _, db := range []float64{-12, -6, 6, 12} {
		y := dbToY(db)
		gridPath.MoveTo2(padL, y)
		gridPath.LineTo2(fw-padR, y)
	}
	for _, f := range player.EqualizerBandFreqs {
		x := freqToX(f)
		gridPath.MoveTo2(x, padT)
		gridPath.LineTo2(x, fh-padB)
	}
	p.DrawPath(gridPath)
	gridPath.Delete()
	gridPen.Delete()

	// Emphasized 0 dB reference line.
	zeroY := dbToY(0)
	zeroColor := qt.QColor_FromRgb3(border.Red(), border.Green(), border.Blue(), 120)
	zeroPen := qt.NewQPen3(zeroColor)
	zeroPen.SetWidthF(1.1)
	p.SetPenWithPen(zeroPen)
	zeroPath := qt.NewQPainterPath()
	zeroPath.MoveTo2(padL, zeroY)
	zeroPath.LineTo2(fw-padR, zeroY)
	p.DrawPath(zeroPath)
	zeroPath.Delete()
	zeroPen.Delete()

	// Evaluate exact analytical frequency response curve across the plot width.
	cfg := eq.playerConfig()
	cfg.Enabled = true // always preview the shape (dimmed via accent color when bypassed)
	const samples = 140
	curve := qt.NewQPainterPath()
	fill := qt.NewQPainterPath()
	for i := 0; i <= samples; i++ {
		t := float64(i) / samples
		freq := math.Pow(10, minLog+t*(maxLog-minLog))
		db := cfg.ResponseDB(freq)
		x := padL + t*plotW
		y := dbToY(db)
		if i == 0 {
			curve.MoveTo2(x, y)
			fill.MoveTo2(x, zeroY)
			fill.LineTo2(x, y)
		} else {
			curve.LineTo2(x, y)
			fill.LineTo2(x, y)
		}
	}
	fill.LineTo2(fw-padR, zeroY)
	fill.CloseSubpath()

	fillAlpha := 52
	if !eq.state.Enabled {
		fillAlpha = 26
	}
	fillColor := qt.QColor_FromRgb3(accent.Red(), accent.Green(), accent.Blue(), fillAlpha)
	fillBrush := qt.NewQBrush3(fillColor)
	p.FillPath(fill, fillBrush)
	fillBrush.Delete()
	fill.Delete()

	curvePen := qt.NewQPen3(accent)
	curvePen.SetWidthF(2.2)
	curvePen.SetCapStyle(qt.RoundCap)
	curvePen.SetJoinStyle(qt.RoundJoin)
	p.SetPenWithPen(curvePen)
	p.SetBrush(noBrush)
	p.DrawPath(curve)
	curvePen.Delete()
	curve.Delete()

	// Band markers along the curve.
	dotBrush := qt.NewQBrush3(accent)
	dots := qt.NewQPainterPath()
	for _, f := range player.EqualizerBandFreqs {
		x := freqToX(f)
		y := dbToY(cfg.ResponseDB(f))
		dots.AddEllipse2(x-3, y-3, 6, 6)
	}
	p.FillPath(dots, dotBrush)
	dotBrush.Delete()
	dots.Delete()
	noBrush.Delete()

	p.End()
	pix := qt.QPixmap_FromImage(img)
	pix.SetDevicePixelRatio(dpr)
	eq.graphLabel.SetPixmap(pix)
}

func formatEQDB(db float64) string {
	if math.Abs(db) < 0.05 {
		return "0.0"
	}
	if db > 0 {
		return fmt.Sprintf("+%.1f", db)
	}
	return fmt.Sprintf("%.1f", db)
}
