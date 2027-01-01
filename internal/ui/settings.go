package ui

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/devgianlu/go-librespot/daemon"
	qt "github.com/mappu/miqt/qt6"
	"github.com/mappu/miqt/qt6/mainthread"

	"github.com/tenebraemiles/tenebraefy/internal/kf6"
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
	dlg.SetWindowTitle("Settings — Tenebraefy")
	dlg.SetAttribute(qt.WA_DeleteOnClose)
	dlg.SetMinimumWidth(480)
	// The dialog is deleted once closed; results arriving later must not
	// touch it.
	closed := false
	dlg.OnFinished(func(int) { closed = true })
	dlg.OnDestroyed(func() { closed = true })

	account := qt.NewQLabel3("Checking your Spotify account…")
	account.SetWordWrap(true)

	// --- Stream quality ---
	qualityGroup := qt.NewQGroupBox3("Stream quality")
	options := qt.NewQButtonGroup2(dlg.QObject)
	qualityLayout := qt.NewQVBoxLayout2()
	var radios []*qt.QRadioButton
	for _, bitrate := range settings.Bitrates {
		radio := qt.NewQRadioButton3(qualityLabel(bitrate))
		radio.SetChecked(bitrate == prefs.Bitrate)
		options.AddButton2(radio.QAbstractButton, bitrate)
		qualityLayout.AddWidget(radio.QWidget)
		radios = append(radios, radio)
	}
	lossless := qt.NewQRadioButton3("Lossless (FLAC)")
	lossless.SetEnabled(false)
	lossless.SetToolTip("Lossless streams need a decryption component that tenebraefy does not include.")
	qualityLayout.AddWidget(lossless.QWidget)
	note := qt.NewQLabel3("Higher quality uses more data. Changes apply from the next track.")
	note.SetWordWrap(true)
	note.SetStyleSheet("color: palette(placeholder-text);")
	qualityLayout.AddWidget(note.QWidget)
	qualityGroup.SetLayout(qualityLayout.QLayout)

	// --- Audio & Playback ---
	audioGroup := qt.NewQGroupBox3("Audio & playback")
	audioLayout := qt.NewQVBoxLayout2()

	normCheck := qt.NewQCheckBox3("Normalize volume across tracks")
	normCheck.SetChecked(!prefs.NormalisationDisabled)

	albumGainCheck := qt.NewQCheckBox3("Use album loudness gain when normalizing")
	albumGainCheck.SetChecked(prefs.NormalisationAlbumGain)
	albumGainCheck.SetEnabled(!prefs.NormalisationDisabled)
	normCheck.OnToggled(func(checked bool) { albumGainCheck.SetEnabled(checked) })

	autoplayCheck := qt.NewQCheckBox3("Autoplay similar songs when your music ends")
	autoplayCheck.SetChecked(!prefs.DisableAutoplay)

	crossfadeRow := qt.NewQHBoxLayout2()
	crossfadeRow.AddWidget(qt.NewQLabel3("Crossfade songs:").QWidget)
	crossfadeSpin := qt.NewQSpinBox2()
	crossfadeSpin.SetRange(0, settings.MaxCrossfadeMs/1000)
	crossfadeSpin.SetSuffix(" s")
	crossfadeSpin.SetValue(prefs.CrossfadeMs / 1000)
	crossfadeRow.AddWidget(crossfadeSpin.QWidget)
	crossfadeRow.AddStretch()

	audioNote := qt.NewQLabel3("Changing audio engine options reconnects playback.")
	audioNote.SetWordWrap(true)
	audioNote.SetStyleSheet("color: palette(placeholder-text);")

	audioLayout.AddWidget(normCheck.QWidget)
	audioLayout.AddWidget(albumGainCheck.QWidget)
	audioLayout.AddWidget(autoplayCheck.QWidget)
	audioLayout.AddLayout(crossfadeRow.QLayout)
	audioLayout.AddWidget(audioNote.QWidget)
	audioGroup.SetLayout(audioLayout.QLayout)

	// --- Lyrics ---
	lyricsGroup := qt.NewQGroupBox3("Lyrics")
	lyricsLayout := qt.NewQVBoxLayout2()

	lyricsOffsetRow := qt.NewQHBoxLayout2()
	lyricsOffsetRow.AddWidget(qt.NewQLabel3("Sync offset:").QWidget)
	lyricsOffsetSpin := qt.NewQSpinBox2()
	lyricsOffsetSpin.SetRange(settings.MinLyricsOffsetMs, settings.MaxLyricsOffsetMs)
	lyricsOffsetSpin.SetSingleStep(50)
	lyricsOffsetSpin.SetSuffix(" ms")
	lyricsOffsetSpin.SetValue(prefs.LyricsOffsetMs)
	lyricsOffsetSpin.SetToolTip("Positive values highlight lyric lines earlier; negative values highlight them later.")
	lyricsOffsetRow.AddWidget(lyricsOffsetSpin.QWidget)
	lyricsOffsetRow.AddStretch()

	chosenLyricsFont := prefs.LyricsFont
	defaultLyricsFont := w.lyrics.defaultLyricsFont()
	dlg.OnDestroyed(func() { defaultLyricsFont.Delete() })

	lyricsFontRow := qt.NewQHBoxLayout2()
	lyricsFontRow.AddWidget(qt.NewQLabel3("Font:").QWidget)
	lyricsFontLabel := qt.NewQLabel3(describeLyricsFont(chosenLyricsFont, defaultLyricsFont))
	lyricsFontLabel.SetStyleSheet("color: palette(placeholder-text);")
	lyricsFontRow.AddWidget2(lyricsFontLabel.QWidget, 1)

	chooseFontBtn := qt.NewQPushButton3("Choose…")
	if ic := uiIcon("preferences-desktop-font"); ic != nil && !ic.IsNull() {
		chooseFontBtn.SetIcon(ic)
	}
	resetFontBtn := qt.NewQPushButton3("Reset")
	resetFontBtn.SetEnabled(chosenLyricsFont != "")

	chooseFontBtn.OnClicked(func() {
		initFont := w.lyrics.buildLyricsFont(chosenLyricsFont)
		defer initFont.Delete()
		var ok bool
		picked := qt.QFontDialog_GetFont5(&ok, initFont, dlg.QWidget, "Choose Lyrics Font")
		if !ok {
			return
		}
		chosenLyricsFont = picked.ToString()
		lyricsFontLabel.SetText(describeLyricsFont(chosenLyricsFont, defaultLyricsFont))
		resetFontBtn.SetEnabled(true)
	})
	resetFontBtn.OnClicked(func() {
		chosenLyricsFont = ""
		lyricsFontLabel.SetText(describeLyricsFont("", defaultLyricsFont))
		resetFontBtn.SetEnabled(false)
	})

	lyricsFontRow.AddWidget(chooseFontBtn.QWidget)
	lyricsFontRow.AddWidget(resetFontBtn.QWidget)

	lyricsLayout.AddLayout(lyricsOffsetRow.QLayout)
	lyricsLayout.AddLayout(lyricsFontRow.QLayout)
	lyricsGroup.SetLayout(lyricsLayout.QLayout)

	// --- Desktop / Platform integration ---
	groupTitle := "Desktop & KDE integration"
	trayLabel := "Keep playing in the KDE system tray when the window is closed or minimized"
	trayTip := "Closing or minimizing hides the window and playback continues. " +
		"Left-click the tray icon to show the window, middle-click to play/pause, or scroll to adjust volume."
	notifyLabel := "Show a KDE desktop notification when the song changes while hidden"
	notifyTip := ""
	if runtime.GOOS == "windows" {
		groupTitle = "Windows integration"
		trayLabel = "Keep playing in the Windows system tray when the window is closed or minimized"
		trayTip = "Closing or minimizing hides the window and playback continues. " +
			"Left-click the tray icon to show the window, middle-click to play/pause, or right-click for playback controls."
		notifyLabel = "Show a Windows notification when the song changes while hidden"
		notifyTip = "Displays a Windows notification when a new song starts while the window is hidden or unfocused. Requires the Windows system tray option above."
	}

	windowGroup := qt.NewQGroupBox3(groupTitle)
	toTray := qt.NewQCheckBox3(trayLabel)
	toTray.SetChecked(prefs.MinimizeToTray)
	toTray.SetToolTip(trayTip)

	notifyCheck := qt.NewQCheckBox3(notifyLabel)
	notifyCheck.SetChecked(prefs.TrackNotifications)
	if notifyTip != "" {
		notifyCheck.SetToolTip(notifyTip)
	}
	if runtime.GOOS == "windows" {
		notifyCheck.SetEnabled(prefs.MinimizeToTray)
		toTray.OnToggled(func(checked bool) { notifyCheck.SetEnabled(checked) })
	}

	windowLayout := qt.NewQVBoxLayout2()
	windowLayout.AddWidget(toTray.QWidget)
	windowLayout.AddWidget(notifyCheck.QWidget)
	windowGroup.SetLayout(windowLayout.QLayout)

	buttons := qt.NewQDialogButtonBox4(qt.QDialogButtonBox__Ok | qt.QDialogButtonBox__Cancel)
	buttons.OnRejected(dlg.Reject)
	buttons.OnAccepted(func() {
		// Reload latest settings so layout, theme, or equalizer changes made
		// while this dialog was open are preserved.
		latest, err := settings.Load(w.configDir)
		if err != nil {
			latest = prefs
		}
		chosen := latest
		if bitrate := options.CheckedId(); bitrate > 0 {
			chosen.Bitrate = bitrate
		}
		chosen.NormalisationDisabled = !normCheck.IsChecked()
		chosen.NormalisationAlbumGain = albumGainCheck.IsChecked()
		chosen.DisableAutoplay = !autoplayCheck.IsChecked()
		chosen.CrossfadeMs = crossfadeSpin.Value() * 1000
		chosen.LyricsOffsetMs = lyricsOffsetSpin.Value()
		chosen.LyricsFont = chosenLyricsFont
		chosen.MinimizeToTray = toTray.IsChecked()
		chosen.TrackNotifications = notifyCheck.IsChecked()

		changed := chosen.Bitrate != latest.Bitrate ||
			chosen.NormalisationDisabled != latest.NormalisationDisabled ||
			chosen.NormalisationAlbumGain != latest.NormalisationAlbumGain ||
			chosen.DisableAutoplay != latest.DisableAutoplay ||
			chosen.CrossfadeMs != latest.CrossfadeMs ||
			chosen.LyricsOffsetMs != latest.LyricsOffsetMs ||
			chosen.LyricsFont != latest.LyricsFont ||
			chosen.MinimizeToTray != latest.MinimizeToTray ||
			chosen.TrackNotifications != latest.TrackNotifications
		if changed {
			w.saveSettings(latest, chosen)
		}
		dlg.Accept()
	})

	layout := qt.NewQVBoxLayout2()
	layout.AddWidget(account.QWidget)
	layout.AddWidget(qualityGroup.QWidget)
	layout.AddWidget(audioGroup.QWidget)
	layout.AddWidget(lyricsGroup.QWidget)
	layout.AddWidget(windowGroup.QWidget)
	layout.AddWidget(buttons.QWidget)
	dlg.SetLayout(layout.QLayout)
	dlg.Open()
	kf6.SyncWindowTitleBar(dlg.QWidget)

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

// saveSettings stores the settings chosen in the dialog and applies what
// changed from old.
func (w *Window) saveSettings(old, chosen settings.Settings) {
	if err := settings.Save(w.configDir, chosen); err != nil {
		w.banner.Show(kf6.MessageError, "Failed to save settings: "+err.Error())
		return
	}

	w.trackNotifications = chosen.TrackNotifications
	if chosen.LyricsOffsetMs != old.LyricsOffsetMs {
		w.lyrics.setOffset(chosen.LyricsOffsetMs, false)
	}
	if chosen.LyricsFont != old.LyricsFont {
		w.lyrics.setFont(chosen.LyricsFont, false)
	}
	if chosen.MinimizeToTray != old.MinimizeToTray {
		w.tray.setEnabled(chosen.MinimizeToTray)
	}

	engineRestartNeeded := chosen.NormalisationDisabled != old.NormalisationDisabled ||
		chosen.NormalisationAlbumGain != old.NormalisationAlbumGain ||
		chosen.CrossfadeMs != old.CrossfadeMs ||
		chosen.DisableAutoplay != old.DisableAutoplay

	if engineRestartNeeded {
		w.statusFor("Reconnecting playback engine to apply audio settings…", 5*time.Second)
		w.restartEngine(false)
		return
	}

	if chosen.Bitrate != old.Bitrate {
		w.statusFor("Stream quality set to "+qualityLabel(chosen.Bitrate)+". It applies from the next track.", 5*time.Second)
		w.applyStreamQuality(chosen.Bitrate)
	}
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
			mainthread.Start(func() {
				if w.engine == e && !w.quitting {
					w.reportError(err)
				}
			})
		}
	}()
}

func titleCase(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
