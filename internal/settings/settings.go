// Package settings stores the user's preferences.
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

// Bitrates are the stream qualities, in kbps, that can be chosen.
var Bitrates = []int{96, 160, 320}

const (
	DefaultBitrate    = 320
	MaxCrossfadeMs    = 12000
	MinLyricsOffsetMs = -2000
	MaxLyricsOffsetMs = 2000
)

type Settings struct {
	// Bitrate is the preferred stream quality in kbps, one of Bitrates.
	Bitrate int `json:"bitrate"`
	// MinimizeToTray hides the closed/minimized window to the KDE tray.
	MinimizeToTray bool `json:"minimize_to_tray"`
	// TrackNotifications sends a KDE Plasma notification when the track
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
}

func path(configDir string) string {
	return filepath.Join(configDir, "settings.json")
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
	return s, nil
}

// Save writes the settings to configDir, replacing the file atomically.
func Save(configDir string, s Settings) error {
	if err := os.MkdirAll(configDir, 0o700); err != nil {
		return fmt.Errorf("creating config directory: %w", err)
	}

	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}

	tmp, err := os.CreateTemp(configDir, "settings.json.*.tmp")
	if err != nil {
		return fmt.Errorf("writing settings: %w", err)
	}
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		return fmt.Errorf("writing settings: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmp.Name())
		return fmt.Errorf("writing settings: %w", err)
	}
	if err := os.Rename(tmp.Name(), path(configDir)); err != nil {
		_ = os.Remove(tmp.Name())
		return fmt.Errorf("writing settings: %w", err)
	}
	return nil
}
