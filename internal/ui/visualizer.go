package ui

import (
	"time"

	qt "github.com/mappu/miqt/qt6"

	"github.com/tenebraemiles/tenebraefy/internal/model"
	"github.com/tenebraemiles/tenebraefy/internal/settings"
	"github.com/tenebraemiles/tenebraefy/internal/visualizer"
)

type vizStyleOption struct {
	key   string
	label string
	mode  visualizer.Mode
}

var vizStyles = []vizStyleOption{
	{key: "bars", label: "Neon Bars", mode: visualizer.ModeNeonBars},
	{key: "wave", label: "Aurora Wave", mode: visualizer.ModeAuroraWave},
	{key: "eclipse", label: "Eclipse Radial", mode: visualizer.ModeEclipseRadial},
}

// visualizerView renders a live 60 FPS GPU-accelerated audio spectrum
// visualizer inside the middle panel, with automatic CPU fallback.
type visualizerView struct {
	w *Window

	widget       *qt.QWidget
	title        *qt.QLabel
	styleCombo   *qt.QComboBox
	backendBadge *qt.QLabel
	canvasHost   *qt.QWidget
	canvasLayout *qt.QVBoxLayout

	renderer visualizer.Renderer
	analyzer *visualizer.Analyzer
	timer    *qt.QTimer

	mode       visualizer.Mode
	active     bool
	winVisible bool
	updating   bool
	lastTick   time.Time
	lastBadge  string
	pcm        [visualizer.FFTSize]float32
}

func newVisualizerView(w *Window) *visualizerView {
	v := &visualizerView{
		w:          w,
		widget:     qt.NewQWidget2(),
		analyzer:   visualizer.NewAnalyzer(),
		mode:       visualizer.ModeNeonBars,
		winVisible: true,
	}

	v.title = qt.NewQLabel3("Visualizer")
	v.title.SetStyleSheet("font-size: 16pt; font-weight: bold;")
	v.title.SetMinimumWidth(1)
	v.title.SetSizePolicy2(qt.QSizePolicy__Ignored, qt.QSizePolicy__Preferred)
	v.title.OnResizeEvent(func(super func(*qt.QResizeEvent), event *qt.QResizeEvent) {
		super(event)
		setElidedText(v.title, v.title.ToolTip())
	})

	styleLabel := qt.NewQLabel3("Style:")
	styleLabel.SetStyleSheet("color: palette(placeholder-text);")

	v.styleCombo = qt.NewQComboBox2()
	for _, opt := range vizStyles {
		v.styleCombo.AddItem(opt.label)
	}
	v.styleCombo.SetToolTip("Choose visualizer style")
	v.styleCombo.OnCurrentIndexChanged(func(idx int) {
		if v.updating || idx < 0 || idx >= len(vizStyles) {
			return
		}
		v.mode = vizStyles[idx].mode
		v.persistMode(vizStyles[idx].key)
	})

	v.backendBadge = qt.NewQLabel2()
	v.backendBadge.SetStyleSheet("color: palette(placeholder-text); font-size: 8.5pt;")

	headerRow := qt.NewQHBoxLayout2()
	headerRow.SetContentsMargins(0, 0, 0, 6)
	headerRow.SetSpacing(8)
	headerRow.AddWidget2(v.title.QWidget, 1)
	headerRow.AddWidget(v.backendBadge.QWidget)
	headerRow.AddSpacing(4)
	headerRow.AddWidget(styleLabel.QWidget)
	headerRow.AddWidget(v.styleCombo.QWidget)

	v.canvasHost = qt.NewQWidget2()
	v.canvasHost.SetSizePolicy2(qt.QSizePolicy__Expanding, qt.QSizePolicy__Expanding)
	v.canvasHost.SetMinimumSize2(160, 120)
	v.canvasLayout = qt.NewQVBoxLayout2()
	v.canvasLayout.SetContentsMargins(0, 0, 0, 0)
	v.canvasHost.SetLayout(v.canvasLayout.QLayout)

	layout := qt.NewQVBoxLayout2()
	layout.SetContentsMargins(0, 0, 0, 0)
	layout.AddLayout(headerRow.QLayout)
	layout.AddWidget2(v.canvasHost, 1)
	v.widget.SetLayout(layout.QLayout)

	v.timer = qt.NewQTimer2(v.widget.QObject)
	v.timer.SetInterval(16) // ~60 FPS
	v.timer.OnTimeout(v.tick)

	v.show(model.Track{})
	return v
}

// ensureRenderer initializes the GPU (Direct3D 11 / OpenGL) or software
// renderer lazily the first time the visualizer is actually opened, avoiding
// startup overhead and native child HWND creation when unused.
func (v *visualizerView) ensureRenderer() {
	if v.renderer != nil {
		return
	}
	v.renderer = visualizer.NewRenderer(v.canvasHost)
	v.canvasLayout.AddWidget(v.renderer.Widget())
	v.renderer.Widget().Show()
	v.syncBackendBadge()
}

func (v *visualizerView) syncBackendBadge() {
	if v.renderer == nil {
		return
	}
	name := v.renderer.BackendName()
	if name == v.lastBadge {
		return
	}
	v.lastBadge = name
	v.backendBadge.SetText(name)
	v.backendBadge.SetToolTip("Active visualizer rendering backend: " + name)
}

func (v *visualizerView) setModeKey(key string) {
	v.updating = true
	defer func() { v.updating = false }()
	for i, opt := range vizStyles {
		if opt.key == key {
			v.mode = opt.mode
			v.styleCombo.SetCurrentIndex(i)
			return
		}
	}
	v.mode = visualizer.ModeNeonBars
	v.styleCombo.SetCurrentIndex(0)
}

func (v *visualizerView) persistMode(key string) {
	if v.w.configDir == "" {
		return
	}
	prefs, err := settings.Load(v.w.configDir)
	if err != nil || prefs.VisualizerMode == key {
		return
	}
	prefs.VisualizerMode = key
	if err := settings.Save(v.w.configDir, prefs); err != nil {
		v.w.log.Warn("saving visualizer mode", "error", err)
	}
}

func (v *visualizerView) show(track model.Track) {
	if track.URI == "" {
		setElidedText(v.title, "Visualizer")
		return
	}
	setElidedText(v.title, trackHeading(track))
}

func (v *visualizerView) start(track model.Track) {
	v.show(track)
	v.ensureRenderer()
	v.active = true
	v.syncRunning()
}

func (v *visualizerView) stop() {
	v.active = false
	v.syncRunning()
}

func (v *visualizerView) setWindowVisible(visible bool) {
	if v.winVisible == visible {
		return
	}
	v.winVisible = visible
	v.syncRunning()
}

// syncEngineActive re-enables the audio tap after an engine reconnect while
// the visualizer tab is already open.
func (v *visualizerView) syncEngineActive() {
	if v.w.engine != nil {
		v.w.engine.SetVisualizerActive(v.active && v.winVisible)
	}
}

func (v *visualizerView) syncRunning() {
	run := v.active && v.winVisible && !v.w.quitting
	if v.w.engine != nil {
		v.w.engine.SetVisualizerActive(run)
	}
	if run {
		v.lastTick = time.Now()
		if !v.timer.IsActive() {
			v.timer.Start2()
		}
	} else {
		v.timer.Stop()
	}
}

func (v *visualizerView) refreshTheme() {
	if v.active && v.winVisible && v.renderer != nil {
		v.tick()
	}
}

func (v *visualizerView) close() {
	v.stop()
	if v.renderer != nil {
		v.renderer.Close()
		v.renderer = nil
	}
}

func (v *visualizerView) isDarkTheme() bool {
	pal := qt.QApplication_Palette(nil)
	if pal == nil {
		pal = qt.QGuiApplication_Palette()
	}
	return pal.ColorWithCr(qt.QPalette__Window).Lightness() < 128
}

func (v *visualizerView) tick() {
	if !v.active || !v.winVisible || v.w.quitting || v.renderer == nil {
		return
	}
	now := time.Now()
	dt := now.Sub(v.lastTick).Seconds()
	v.lastTick = now

	var writePos uint64
	playing := v.w.np != nil && v.w.np.playing
	if v.w.engine != nil && playing {
		writePos = v.w.engine.SnapshotAudio(v.pcm[:])
	}

	frame := v.analyzer.Update(v.pcm[:], writePos, dt, playing)
	v.renderer.Render(&frame, v.mode, v.isDarkTheme())
	v.syncBackendBadge()
}
