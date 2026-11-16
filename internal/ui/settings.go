package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/devgianlu/go-librespot/daemon"
	qt "github.com/mappu/miqt/qt6"
	"github.com/mappu/miqt/qt6/mainthread"

	"github.com/tenebraemiles/tenebraefy/internal/settings"
)

// qualityNames labels the stream bitrates the way the Spotify apps do.
var qualityNames = map[int]string{
	96:  "Low",
	160: "Normal",
	320: "Very high",
}

func qualityLabel(bitrate int) string {
	return fmt.Sprintf("%s (%d kbps)", qualityNames[bitrate], bitrate)
}

// showSettings opens the settings dialog.
func (w *Window) showSettings() {
	prefs, err := settings.Load(w.configDir)
	if err != nil {
		w.log.Warn("loading settings", "error", err)
	}

	dlg := qt.NewQDialog(w.window.QWidget)
	dlg.SetWindowTitle("Settings")
	dlg.SetAttribute(qt.WA_DeleteOnClose)
	dlg.SetMinimumWidth(420)
	// The dialog is deleted once closed; results arriving later must not
	// touch it.
	closed := false
	dlg.OnFinished(func(int) { closed = true })

	account := qt.NewQLabel3("Checking your Spotify account…")
	account.SetWordWrap(true)

	group := qt.NewQGroupBox3("Stream quality")
	options := qt.NewQButtonGroup2(dlg.QObject)
	groupLayout := qt.NewQVBoxLayout2()
	var radios []*qt.QRadioButton
	for _, bitrate := range settings.Bitrates {
		radio := qt.NewQRadioButton3(qualityLabel(bitrate))
		radio.SetChecked(bitrate == prefs.Bitrate)
		options.AddButton2(radio.QAbstractButton, bitrate)
		groupLayout.AddWidget(radio.QWidget)
		radios = append(radios, radio)
	}
	lossless := qt.NewQRadioButton3("Lossless (FLAC)")
	lossless.SetEnabled(false)
	lossless.SetToolTip("Lossless streams need a decryption component that tenebraefy does not include.")
	groupLayout.AddWidget(lossless.QWidget)
	note := qt.NewQLabel3("Higher quality uses more data. Changes apply from the next track.")
	note.SetWordWrap(true)
	note.SetStyleSheet("color: palette(placeholder-text);")
	groupLayout.AddWidget(note.QWidget)
	group.SetLayout(groupLayout.QLayout)

	buttons := qt.NewQDialogButtonBox4(qt.QDialogButtonBox__Ok | qt.QDialogButtonBox__Cancel)
	buttons.OnRejected(dlg.Reject)
	buttons.OnAccepted(func() {
		bitrate := options.CheckedId()
		if bitrate != prefs.Bitrate {
			w.saveStreamQuality(bitrate)
		}
		dlg.Accept()
	})

	layout := qt.NewQVBoxLayout2()
	layout.AddWidget(account.QWidget)
	layout.AddWidget(group.QWidget)
	layout.AddWidget(buttons.QWidget)
	dlg.SetLayout(layout.QLayout)
	dlg.Open()

	e := w.engine
	if e == nil {
		account.SetText(notLoggedIn)
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
		defer cancel()
		quality, err := e.StreamQuality(ctx)

		mainthread.Start(func() {
			if closed {
				return
			}
			switch {
			case errors.Is(err, daemon.ErrNoSession):
				account.SetText(notLoggedIn)
			case err != nil:
				account.SetText("Could not check your Spotify account: " + err.Error())
			case quality.AccountType == "premium":
				account.SetText("Spotify Premium: every quality below is available.")
			case quality.AccountType == "":
				account.SetText("Spotify has not reported your account type yet. Try again in a moment.")
			default:
				account.SetText(fmt.Sprintf("Spotify %s: playing music in tenebraefy requires Spotify Premium.",
					titleCase(quality.AccountType)))
				for _, radio := range radios {
					radio.SetEnabled(false)
				}
			}
		})
	}()
}

const notLoggedIn = "Log in to see what your account allows. " +
	"Your choice is saved and used once you are logged in."

// saveStreamQuality stores the stream quality and applies it to the engine.
func (w *Window) saveStreamQuality(bitrate int) {
	prefs, _ := settings.Load(w.configDir)
	prefs.Bitrate = bitrate
	if err := settings.Save(w.configDir, prefs); err != nil {
		qt.QMessageBox_Critical(w.window.QWidget, "tenebraefy", "Failed to save the settings:\n\n"+err.Error())
		return
	}

	w.statusFor("Stream quality set to "+qualityLabel(bitrate)+". It applies from the next track.", 5*time.Second)
	w.applyStreamQuality(bitrate)
}

// applyStreamQuality hands the bitrate to the engine. Before login there is no
// session to take it; it is applied again once playback is ready.
func (w *Window) applyStreamQuality(bitrate int) {
	e := w.engine
	if e == nil {
		return
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
		defer cancel()

		err := e.SetStreamQuality(ctx, bitrate)
		if err != nil && !errors.Is(err, daemon.ErrNoSession) {
			mainthread.Start(func() { w.reportError(err) })
		}
	}()
}

func titleCase(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
