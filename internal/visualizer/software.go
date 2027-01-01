package visualizer

import (
	"math"

	qt "github.com/mappu/miqt/qt6"
)

// SoftwareRenderer is the 60 FPS QPainter fallback visualizer used when no
// hardware GPU backend is available.
type SoftwareRenderer struct {
	label *qt.QLabel
}

func NewSoftwareRenderer(parent *qt.QWidget) *SoftwareRenderer {
	lbl := qt.NewQLabel(parent)
	lbl.SetAlignment(qt.AlignCenter)
	lbl.SetSizePolicy2(qt.QSizePolicy__Ignored, qt.QSizePolicy__Ignored)
	lbl.SetMinimumSize2(160, 120)
	return &SoftwareRenderer{label: lbl}
}

func (s *SoftwareRenderer) Widget() *qt.QWidget { return s.label.QWidget }
func (s *SoftwareRenderer) BackendName() string { return "Software (CPU)" }
func (s *SoftwareRenderer) Close()              {}

func (s *SoftwareRenderer) Render(frame *Frame, mode Mode, dark bool) {
	if s.label == nil || !s.label.IsVisible() {
		return
	}
	w := s.label.Width()
	h := s.label.Height()
	if w < 32 || h < 32 {
		return
	}
	dpr := s.label.DevicePixelRatioF()
	if dpr <= 0 {
		dpr = 1
	}
	// Cap render DPR at 1.5 for software path so 4K monitors stay smooth 60 FPS.
	renderDPR := min(dpr, 1.5)
	pxW := max(int(float64(w)*renderDPR+0.5), 1)
	pxH := max(int(float64(h)*renderDPR+0.5), 1)

	img := qt.NewQImage3(pxW, pxH, qt.QImage__Format_ARGB32_Premultiplied)
	defer img.Delete()

	p := qt.NewQPainter2(img.QPaintDevice)
	defer p.Delete()
	p.SetRenderHint(qt.QPainter__Antialiasing)
	p.Scale(renderDPR, renderDPR)

	fw, fh := float64(w), float64(h)

	// Background fill.
	bgColor := qt.QColor_FromRgb2(10, 12, 18)
	if !dark {
		bgColor = qt.QColor_FromRgb2(242, 244, 248)
	}
	bgBrush := qt.NewQBrush3(bgColor)
	bgPath := qt.NewQPainterPath()
	bgPath.AddRoundedRect2(0, 0, fw, fh, 10, 10)
	p.FillPath(bgPath, bgBrush)
	bgPath.Delete()
	bgBrush.Delete()

	switch mode {
	case ModeAuroraWave:
		drawSoftwareWave(p, fw, fh, frame, dark)
	case ModeEclipseRadial:
		drawSoftwareEclipse(p, fw, fh, frame, dark)
	default:
		drawSoftwareBars(p, fw, fh, frame, dark)
	}

	p.End()
	pix := qt.QPixmap_FromImage(img)
	pix.SetDevicePixelRatio(renderDPR)
	s.label.SetPixmap(pix)
}

func spectrumRGB(t float64) (int, int, int) {
	// Emerald (#1ed760) -> Cyan (#00d4ff) -> Electric Violet (#9b5de5)
	if t < 0.5 {
		u := t * 2
		r := int(30*(1-u) + 0*u)
		g := int(215*(1-u) + 212*u)
		b := int(96*(1-u) + 255*u)
		return r, g, b
	}
	u := (t - 0.5) * 2
	r := int(0*(1-u) + 168*u)
	g := int(212*(1-u) + 85*u)
	b := int(255*(1-u) + 247*u)
	return r, g, b
}

func drawSoftwareBars(p *qt.QPainter, fw, fh float64, frame *Frame, dark bool) {
	padX := 18.0
	baseY := fh * 0.74
	maxH := fh * 0.62
	reflH := fh * 0.20
	usableW := fw - padX*2
	step := usableW / BarCount
	barW := max(step*0.72, 2.0)

	// Subtle baseline.
	lineAlpha := 48
	if !dark {
		lineAlpha = 60
	}
	basePen := qt.NewQPen3(qt.QColor_FromRgb3(120, 140, 170, lineAlpha))
	basePen.SetWidthF(1)
	p.SetPenWithPen(basePen)
	baseLine := qt.NewQPainterPath()
	baseLine.MoveTo2(padX, baseY)
	baseLine.LineTo2(fw-padX, baseY)
	p.DrawPath(baseLine)
	baseLine.Delete()
	basePen.Delete()

	for i := 0; i < BarCount; i++ {
		t := float64(i) / float64(BarCount-1)
		r, g, b := spectrumRGB(t)
		val := float64(frame.Bars[i])
		pk := float64(frame.Peaks[i])
		x := padX + float64(i)*step + (step-barW)*0.5
		bh := max(val*maxH, 2.0)

		// Main glowing bar.
		barPath := qt.NewQPainterPath()
		barPath.AddRoundedRect2(x, baseY-bh, barW, bh, min(barW*0.35, 3), min(barW*0.35, 3))
		br := qt.NewQBrush3(qt.QColor_FromRgb3(r, g, b, 235))
		p.FillPath(barPath, br)
		br.Delete()
		barPath.Delete()

		// Mirror reflection below baseline.
		rh := max(val*reflH, 1.0)
		refPath := qt.NewQPainterPath()
		refPath.AddRoundedRect2(x, baseY+2, barW, rh, 1.5, 1.5)
		refAlpha := 55
		if !dark {
			refAlpha = 40
		}
		refBr := qt.NewQBrush3(qt.QColor_FromRgb3(r, g, b, refAlpha))
		p.FillPath(refPath, refBr)
		refBr.Delete()
		refPath.Delete()

		// Peak-hold cap.
		if pk > 0.02 {
			py := baseY - pk*maxH - 4
			pkPath := qt.NewQPainterPath()
			pkPath.AddRoundedRect2(x, py, barW, 2.6, 1.3, 1.3)
			pkBr := qt.NewQBrush3(qt.QColor_FromRgb3(min(r+70, 255), min(g+70, 255), min(b+70, 255), 245))
			p.FillPath(pkPath, pkBr)
			pkBr.Delete()
			pkPath.Delete()
		}
	}
}

func drawSoftwareWave(p *qt.QPainter, fw, fh float64, frame *Frame, dark bool) {
	padX := 16.0
	midY := fh * 0.56
	maxH := fh * 0.42
	usableW := fw - padX*2

	// Filled spectrum aurora ribbon.
	ribbon := qt.NewQPainterPath()
	ribbon.MoveTo2(padX, midY)
	for i := 0; i < BarCount; i++ {
		x := padX + usableW*float64(i)/float64(BarCount-1)
		y := midY - float64(frame.Bars[i])*maxH
		ribbon.LineTo2(x, y)
	}
	ribbon.LineTo2(fw-padX, midY)
	ribbon.CloseSubpath()

	fillBr := qt.NewQBrush3(qt.QColor_FromRgb3(30, 215, 140, 72))
	p.FillPath(ribbon, fillBr)
	fillBr.Delete()

	strokePen := qt.NewQPen3(qt.QColor_FromRgb3(30, 220, 130, 230))
	strokePen.SetWidthF(2.2)
	noBrush := qt.NewQBrush2(qt.NoBrush)
	p.SetBrush(noBrush)
	p.SetPenWithPen(strokePen)
	p.DrawPath(ribbon)
	strokePen.Delete()
	ribbon.Delete()

	// Real-time oscilloscope waveform overlay.
	wavePath := qt.NewQPainterPath()
	for i := 0; i < WavePoints; i++ {
		x := padX + usableW*float64(i)/float64(WavePoints-1)
		y := midY + float64(frame.Wave[i])*fh*0.28
		if i == 0 {
			wavePath.MoveTo2(x, y)
		} else {
			wavePath.LineTo2(x, y)
		}
	}
	waveColor := qt.QColor_FromRgb3(0, 212, 255, 235)
	if !dark {
		waveColor = qt.QColor_FromRgb3(0, 120, 210, 235)
	}
	wavePen := qt.NewQPen3(waveColor)
	wavePen.SetWidthF(2.0)
	p.SetPenWithPen(wavePen)
	p.DrawPath(wavePath)
	wavePen.Delete()
	wavePath.Delete()
	noBrush.Delete()
}

func drawSoftwareEclipse(p *qt.QPainter, fw, fh float64, frame *Frame, dark bool) {
	cx, cy := fw*0.5, fh*0.5
	minDim := min(fw, fh)
	baseR := minDim*0.20 + float64(frame.BeatEnergy)*minDim*0.035
	maxRay := minDim * 0.24

	// Radial spectrum rays around the eclipse ring.
	for i := 0; i < BarCount; i++ {
		t := float64(i) / float64(BarCount)
		ang := -math.Pi/2 + t*2*math.Pi
		r, g, b := spectrumRGB(t)
		val := float64(frame.Bars[i])
		r0 := baseR + 4
		r1 := r0 + max(val*maxRay, 3.0)

		pen := qt.NewQPen3(qt.QColor_FromRgb3(r, g, b, 235))
		pen.SetWidthF(max(minDim*0.008, 2.2))
		pen.SetCapStyle(qt.RoundCap)
		p.SetPenWithPen(pen)
		ray := qt.NewQPainterPath()
		ray.MoveTo2(cx+r0*math.Cos(ang), cy+r0*math.Sin(ang))
		ray.LineTo2(cx+r1*math.Cos(ang), cy+r1*math.Sin(ang))
		p.DrawPath(ray)
		ray.Delete()
		pen.Delete()
	}

	// Inner obsidian eclipse core & glowing emerald rim.
	coreColor := qt.QColor_FromRgb2(12, 16, 24)
	if !dark {
		coreColor = qt.QColor_FromRgb2(248, 250, 252)
	}
	core := qt.NewQPainterPath()
	core.AddEllipse2(cx-baseR, cy-baseR, baseR*2, baseR*2)
	coreBr := qt.NewQBrush3(coreColor)
	p.FillPath(core, coreBr)
	coreBr.Delete()

	rimPen := qt.NewQPen3(qt.QColor_FromRgb3(30, 215, 96, 220))
	rimPen.SetWidthF(2.5)
	noBrush := qt.NewQBrush2(qt.NoBrush)
	p.SetBrush(noBrush)
	p.SetPenWithPen(rimPen)
	p.DrawPath(core)
	rimPen.Delete()
	noBrush.Delete()
	core.Delete()
}
