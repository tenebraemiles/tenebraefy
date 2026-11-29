package settings

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadDefaultsWithoutFile(t *testing.T) {
	s, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if s.Bitrate != DefaultBitrate {
		t.Errorf("bitrate = %d, want %d", s.Bitrate, DefaultBitrate)
	}
}

func TestSaveAndLoad(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "new")
	if err := Save(dir, Settings{Bitrate: 96, MinimizeToTray: true}); err != nil {
		t.Fatal(err)
	}

	s, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s.Bitrate != 96 || !s.MinimizeToTray {
		t.Errorf("loaded %+v, want bitrate 96 and minimize to tray", s)
	}
}

func TestLoadReplacesUnknownBitrate(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"bitrate": 1411}`), 0o600); err != nil {
		t.Fatal(err)
	}

	s, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s.Bitrate != DefaultBitrate {
		t.Errorf("bitrate = %d, want the default %d", s.Bitrate, DefaultBitrate)
	}
}
