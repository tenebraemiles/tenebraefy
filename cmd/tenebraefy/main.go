package main

import (
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	qt "github.com/mappu/miqt/qt6"

	"github.com/tenebraemiles/tenebraefy/internal/engine"
	"github.com/tenebraemiles/tenebraefy/internal/settings"
	"github.com/tenebraemiles/tenebraefy/internal/ui"
)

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

	qt.NewQApplication(os.Args)
	qt.QCoreApplication_SetApplicationName("tenebraefy")
	qt.QGuiApplication_SetWindowIcon(ui.AppIcon())
	// Desktop shells match windows to tenebraefy.desktop by this name, which
	// is how the taskbar finds the icon when the entry is installed.
	qt.QGuiApplication_SetDesktopFileName("tenebraefy")

	window := ui.NewWindow(ui.Options{
		Log:       log,
		ConfigDir: configDir,
		NewEngine: func() (*engine.Engine, error) {
			prefs, err := settings.Load(configDir)
			if err != nil {
				log.Warn("using default settings", "error", err)
			}
			return engine.New(engine.Options{
				ConfigDir:  configDir,
				CacheDir:   cacheDir,
				DeviceName: "tenebraefy",
				Bitrate:    prefs.Bitrate,
				Log:        log,
			})
		},
	})
	window.Show()

	os.Exit(qt.QApplication_Exec())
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
