package ui

import (
	"context"
	"time"

	qt "github.com/mappu/miqt/qt6"
	"github.com/mappu/miqt/qt6/mainthread"

	"github.com/tenebraemiles/tenebraefy/internal/model"
)

// coverView shows the album cover of the playing track in place of the track
// list, as large as the panel allows.
type coverView struct {
	w *Window

	widget *qt.QWidget
	title  *qt.QLabel
	album  *qt.QLabel
	image  *qt.QLabel

	// url is the cover on show (or being downloaded), pixmap the full-size
	// image once loaded.
	url    string
	pixmap *qt.QPixmap
}

func newCoverView(w *Window) *coverView {
	c := &coverView{w: w}

	c.title = qt.NewQLabel2()
	c.title.SetStyleSheet("font-size: 16pt; font-weight: bold;")
	c.title.SetWordWrap(true)

	c.image = qt.NewQLabel2()
	c.image.SetAlignment(qt.AlignCenter)
	c.image.SetWordWrap(true)
	c.image.SetStyleSheet("font-size: 12pt; color: palette(placeholder-text);")
	// The pixmap follows the label's size, never the other way round.
	c.image.SetSizePolicy2(qt.QSizePolicy__Ignored, qt.QSizePolicy__Ignored)
	c.image.SetMinimumSize2(64, 64)
	c.image.OnResizeEvent(func(super func(*qt.QResizeEvent), event *qt.QResizeEvent) {
		super(event)
		c.fit()
	})

	c.album = qt.NewQLabel2()
	c.album.SetAlignment(qt.AlignCenter)
	c.album.SetWordWrap(true)
	c.album.SetStyleSheet("font-size: 12pt; color: palette(placeholder-text);")

	c.widget = qt.NewQWidget2()
	layout := qt.NewQVBoxLayout2()
	layout.SetContentsMargins(0, 0, 0, 0)
	layout.AddWidget(c.title.QWidget)
	layout.AddWidget2(c.image.QWidget, 1)
	layout.AddWidget(c.album.QWidget)
	c.widget.SetLayout(layout.QLayout)

	c.show(model.Track{})
	return c
}

// show switches the view to the cover of track.
func (c *coverView) show(track model.Track) {
	if track.URI == "" {
		c.title.SetText("Album cover")
		c.album.SetText("")
		c.setMessage("Play a song to see its album cover.")
		return
	}

	c.title.SetText(trackHeading(track))
	c.album.SetText(track.Album)
	if track.CoverURL == c.url && c.url != "" {
		return
	}
	if track.CoverURL == "" {
		c.setMessage("This song has no album cover.")
		return
	}

	c.releasePixmap()
	c.url = track.CoverURL
	c.image.Clear()

	url := track.CoverURL
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		data, err := c.w.covers.get(ctx, url)

		mainthread.Start(func() {
			if c.url != url || c.w.quitting {
				return
			}
			pixmap := qt.NewQPixmap()
			if err != nil || !pixmap.LoadFromDataWithData(data) {
				pixmap.Delete()
				c.w.log.Warn("loading album cover", "url", url, "error", err)
				c.setMessage("Couldn't load the album cover.")
				return
			}
			c.releasePixmap()
			c.pixmap = pixmap
			c.fit()
		})
	}()
}

// hide drops the decoded full-size pixmap when the cover view is not on
// screen; the compressed bytes stay in coverCache for instant re-opening.
func (c *coverView) hide() {
	c.url = ""
	c.releasePixmap()
	c.image.Clear()
}

func (c *coverView) releasePixmap() {
	if c.pixmap != nil {
		c.pixmap.Delete()
		c.pixmap = nil
	}
}

func (c *coverView) setMessage(text string) {
	c.url = ""
	c.releasePixmap()
	c.image.Clear()
	c.image.SetText(text)
}

// fit scales the cover to the largest square that fits the panel.
func (c *coverView) fit() {
	if c.pixmap == nil {
		return
	}
	side := min(c.image.Width(), c.image.Height())
	if side <= 0 {
		return
	}

	dpr := c.image.DevicePixelRatioF()
	if dpr <= 0 {
		dpr = 1
	}
	px := max(int(float64(side)*dpr), 1)
	scaled := c.pixmap.Scaled3(px, px, qt.KeepAspectRatio, qt.SmoothTransformation)
	scaled.SetDevicePixelRatio(dpr)
	c.image.SetPixmap(scaled)
}
