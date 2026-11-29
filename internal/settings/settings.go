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

const DefaultBitrate = 320

type Settings struct {
	// Bitrate is the preferred stream quality in kbps, one of Bitrates.
	Bitrate int `json:"bitrate"`
	// MinimizeToTray hides the minimized window, leaving an icon in the
	// system tray to bring it back.
	MinimizeToTray bool `json:"minimize_to_tray"`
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
