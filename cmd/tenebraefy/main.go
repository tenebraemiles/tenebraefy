package main

import (
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"

	"github.com/devgianlu/go-librespot/player"
	qt "github.com/mappu/miqt/qt6"

	"github.com/tenebraemiles/tenebraefy/internal/engine"
	"github.com/tenebraemiles/tenebraefy/internal/kf6"
	"github.com/tenebraemiles/tenebraefy/internal/settings"
	"github.com/tenebraemiles/tenebraefy/internal/ui"
)

// version is overridden at build time via -ldflags "-X main.version=...".
var version = "0.2.10"

func main() {
	verbose := flag.Bool("v", false, "log debug messages")
	trace := flag.Bool("vv", false, "log debug and trace messages")
	flag.Parse()

	level := slog.LevelInfo
	switch {
	case *trace:
		level = engine.LevelTrace
	case *verbose:
		level = slog.LevelDebug
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))

	configDir, cacheDir, err := dirs()
	if err != nil {
		fmt.Fprintln(os.Stderr, "tenebraefy:", err)
		os.Exit(1)
	}

	// Initialize KDE icon theme before constructing QApplication.
	kf6.InitTheme()
	qt.NewQApplication(os.Args)
	kf6.InitStyle()
	summary := "A native Qt 6 / KDE Spotify client powered by go-librespot"
	if runtime.GOOS == "windows" {
		summary = "A native Qt 6 Spotify client for Windows powered by go-librespot"
	}
	kf6.InitApp(
		"tenebraefy",
		"Tenebraefy",
		version,
		summary,
		"https://github.com/tenebraemiles/tenebraefy",
		"tenebraefy.local",
	)
	qt.QCoreApplication_SetApplicationName("tenebraefy")
	qt.QGuiApplication_SetWindowIcon(ui.AppIcon())
	// Desktop shells match windows to tenebraefy.desktop by this name, which
	// is how the taskbar finds the icon when the entry is installed.
	qt.QGuiApplication_SetDesktopFileName("tenebraefy")

	window := ui.NewWindow(ui.Options{
		Log:       log,
		ConfigDir: configDir,
		CacheDir:  cacheDir,
		NewEngine: func() (*engine.Engine, error) {
			prefs, err := settings.Load(configDir)
			if err != nil {
				log.Warn("using default settings", "error", err)
			}
			return engine.New(engine.Options{
				ConfigDir:              configDir,
				CacheDir:               cacheDir,
				DeviceName:             "tenebraefy",
				Bitrate:                prefs.Bitrate,
				NormalisationDisabled:  prefs.NormalisationDisabled,
				NormalisationAlbumGain: prefs.NormalisationAlbumGain,
				CrossfadeMs:            prefs.CrossfadeMs,
				DisableAutoplay:        prefs.DisableAutoplay,
				Equalizer: player.EqualizerConfig{
					Enabled: prefs.Equalizer.Enabled,
					Preamp:  prefs.Equalizer.Preamp,
					Bands:   prefs.Equalizer.Bands,
				},
				Log:                    log,
			})
		},
	})

	// Enforce a single running instance: launching tenebraefy again activates
	// and raises the existing window.
	singleInstance := kf6.NewDBusService(window.Activate)
	defer singleInstance.Close()

	window.Show()

	code := qt.QApplication_Exec()
	singleInstance.Close()
	os.Exit(code)
}

func dirs() (configDir, cacheDir string, err error) {
	config, err := os.UserConfigDir()
	if err != nil {
		return "", "", err
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", "", err
	}
	return filepath.Join(config, "tenebraefy"), filepath.Join(cache, "tenebraefy"), nil
}
