// Package settings stores the user's preferences.
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"

	"github.com/tenebraemiles/tenebraefy/internal/fsutil"
)

// Bitrates are the stream qualities, in kbps, that can be chosen.
var Bitrates = []int{96, 160, 320}

const (
	DefaultBitrate    = 320
	MaxCrossfadeMs    = 12000
	MinLyricsOffsetMs = -2000
	MaxLyricsOffsetMs = 2000
	EqualizerBands    = 10
	MinEqualizerDB    = -12.0
	MaxEqualizerDB    = 12.0
)

// EqualizerPreset stores preamp and 10-band gain values in dB.
type EqualizerPreset struct {
	Preamp float64                  `json:"preamp,omitempty"`
	Bands  [EqualizerBands]float64  `json:"bands"`
}

// EqualizerSettings stores the user's equalizer configuration and custom presets.
type EqualizerSettings struct {
	Enabled       bool                       `json:"enabled,omitempty"`
	Preset        string                     `json:"preset,omitempty"`
	Preamp        float64                    `json:"preamp,omitempty"`
	Bands         [EqualizerBands]float64    `json:"bands,omitempty"`
	CustomPresets map[string]EqualizerPreset `json:"custom_presets,omitempty"`
}

type Settings struct {
	// Bitrate is the preferred stream quality in kbps, one of Bitrates.
	Bitrate int `json:"bitrate"`
	// MinimizeToTray hides the closed/minimized window to the system tray.
	MinimizeToTray bool `json:"minimize_to_tray"`
	// TrackNotifications sends a desktop notification when the track
	// changes while the window is hidden or unfocused.
	TrackNotifications bool `json:"track_notifications,omitempty"`
	// NormalisationDisabled turns off Spotify's loudness normalization.
	NormalisationDisabled bool `json:"normalisation_disabled,omitempty"`
	// NormalisationAlbumGain normalizes by album loudness instead of track.
	NormalisationAlbumGain bool `json:"normalisation_album_gain,omitempty"`
	// CrossfadeMs is the crossfade duration between tracks, 0..12000 ms.
	CrossfadeMs int `json:"crossfade_ms,omitempty"`
	// DisableAutoplay prevents Spotify from auto-playing similar tracks when
	// a context ends.
	DisableAutoplay bool `json:"disable_autoplay,omitempty"`
	// LyricsOffsetMs shifts synced lyric highlighting earlier (+) or later
	// (-), in milliseconds, to compensate for output latency or LRC timing.
	LyricsOffsetMs int `json:"lyrics_offset_ms,omitempty"`
	// LyricsFont stores a Qt QFont.ToString() description for the lyrics panel;
	// empty uses the application default font at +4 pt.
	LyricsFont string `json:"lyrics_font,omitempty"`
	// BrowseGridView displays Home, Search, Saved Albums, Followed Artists, and
	// Artist tabs as graphical cover/portrait cards instead of tables.
	BrowseGridView bool `json:"browse_grid_view,omitempty"`
	// Equalizer stores the 10-band audio equalizer settings and custom presets.
	Equalizer EqualizerSettings `json:"equalizer,omitempty"`
	// ColorScheme stores the non-KDE color scheme choice ("system", "dark", "light").
	ColorScheme string `json:"color_scheme,omitempty"`
	// VisualizerMode stores the selected live audio visualizer style
	// ("bars", "wave", "eclipse").
	VisualizerMode string `json:"visualizer_mode,omitempty"`
	// WindowGeometry is the base64-encoded QWidget::saveGeometry() bytes.
	WindowGeometry string `json:"window_geometry,omitempty"`
	// WindowState is the base64-encoded QMainWindow::saveState() bytes (docks, etc.).
	WindowState string `json:"window_state,omitempty"`
	// SplitterSizes stores the main horizontal splitter widths (sidebar vs content).
	SplitterSizes []int `json:"splitter_sizes,omitempty"`
	// TrackColWidths stores the main track table column widths.
	TrackColWidths []int `json:"track_col_widths,omitempty"`
	// QueueColWidths stores the Playing Now panel column widths.
	QueueColWidths []int `json:"queue_col_widths,omitempty"`
}

func path(configDir string) string {
	return filepath.Join(configDir, "settings.json")
}

func clampDB(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return max(MinEqualizerDB, min(v, MaxEqualizerDB))
}

func clampEqualizer(eq *EqualizerSettings) {
	eq.Preamp = clampDB(eq.Preamp)
	for i := range eq.Bands {
		eq.Bands[i] = clampDB(eq.Bands[i])
	}
	for name, preset := range eq.CustomPresets {
		preset.Preamp = clampDB(preset.Preamp)
		for i := range preset.Bands {
			preset.Bands[i] = clampDB(preset.Bands[i])
		}
		eq.CustomPresets[name] = preset
	}
}

// Load reads the settings in configDir. Missing or invalid values get their
// defaults, so a missing file is not an error.
func Load(configDir string) (Settings, error) {
	s := Settings{Bitrate: DefaultBitrate}

	data, err := os.ReadFile(path(configDir))
	switch {
	case errors.Is(err, os.ErrNotExist):
		return s, nil
	case err != nil:
		return s, fmt.Errorf("reading settings: %w", err)
	}

	if err := json.Unmarshal(data, &s); err != nil {
		return Settings{Bitrate: DefaultBitrate}, fmt.Errorf("parsing settings: %w", err)
	}
	if !slices.Contains(Bitrates, s.Bitrate) {
		s.Bitrate = DefaultBitrate
	}
	s.CrossfadeMs = max(0, min(s.CrossfadeMs, MaxCrossfadeMs))
	s.LyricsOffsetMs = max(MinLyricsOffsetMs, min(s.LyricsOffsetMs, MaxLyricsOffsetMs))
	clampEqualizer(&s.Equalizer)
	return s, nil
}

// Save writes the settings to configDir, replacing the file atomically.
func Save(configDir string, s Settings) error {
	clampEqualizer(&s.Equalizer)
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := fsutil.WriteFileAtomic(path(configDir), append(data, '\n')); err != nil {
		return fmt.Errorf("writing settings: %w", err)
	}
	return nil
}
