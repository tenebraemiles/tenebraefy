package ui

import (
	"context"
	"errors"
	"time"

	"github.com/devgianlu/go-librespot/daemon"
	qt "github.com/mappu/miqt/qt6"
	"github.com/mappu/miqt/qt6/mainthread"

	"github.com/tenebraemiles/tenebraefy/internal/engine"
	"github.com/tenebraemiles/tenebraefy/internal/model"
)

const (
	queueColTitle = iota
	queueColArtist
	queueColDuration
)

// queueRefreshDelay coalesces the bursts of events a track change produces
// into a single refresh.
const queueRefreshDelay = 200 * time.Millisecond

// queuePanel is the dock listing what plays from the current track on, in the
// order it plays: the shuffled order when shuffle is on.
type queuePanel struct {
	w *Window

	dock  *qt.QDockWidget
	tree  *qt.QTreeWidget
	timer *qt.QTimer

	// gen is bumped by every refresh, so that a poll still waiting for
	// metadata stops once a newer refresh has started.
	gen int
}

func newQueuePanel(w *Window) *queuePanel {
	q := &queuePanel{w: w}

	q.tree = qt.NewQTreeWidget2()
	q.tree.SetColumnCount(3)
	q.tree.SetHeaderLabels([]string{"Title", "Artist", "Duration"})
	q.tree.SetRootIsDecorated(false)
	q.tree.SetIndentation(0)
	q.tree.SetUniformRowHeights(true)
	q.tree.SetAlternatingRowColors(true)
	header := q.tree.Header()
	header.SetStretchLastSection(false)
	header.SetSectionResizeMode2(queueColTitle, qt.QHeaderView__Stretch)
	header.SetSectionResizeMode2(queueColArtist, qt.QHeaderView__Interactive)
	header.SetSectionResizeMode2(queueColDuration, qt.QHeaderView__ResizeToContents)
	header.ResizeSection(queueColArtist, 140)
	q.tree.OnItemDoubleClicked(func(item *qt.QTreeWidgetItem, _ int) { q.skipTo(item) })

	q.dock = qt.NewQDockWidget2("Playing Now")
	q.dock.SetWidget(q.tree.QWidget)
	q.dock.SetMinimumWidth(320)
	q.dock.OnVisibilityChanged(func(visible bool) {
		if visible {
			q.refresh()
		}
	})

	q.timer = qt.NewQTimer2(q.dock.QObject)
	q.timer.SetSingleShot(true)
	q.timer.OnTimeout(q.fetch)

	return q
}

// refresh schedules a reload of the play queue.
func (q *queuePanel) refresh() {
	q.timer.Start(int(queueRefreshDelay.Milliseconds()))
}

// fetch loads the play queue, polling until the engine has resolved the
// metadata of every track. It does nothing while the panel is hidden; showing
// it refreshes it.
func (q *queuePanel) fetch() {
	q.gen++
	e := q.w.engine
	if e == nil {
		q.show(nil)
		return
	}
	if !q.dock.IsVisible() {
		return
	}

	gen := q.gen
	go func() {
		for attempt := 0; ; attempt++ {
			ctx, cancel := context.WithTimeout(context.Background(), listTimeout)
			queue, resolved, err := e.PlayQueue(ctx)
			cancel()

			done := err != nil || resolved || attempt >= tracksPollLimit
			stale := mainthread.Wait2(func() bool {
				if q.gen != gen || q.w.engine != e {
					return true
				}
				switch {
				case errors.Is(err, daemon.ErrNoSession):
					// Not logged in yet; logging in refreshes the panel.
				case err != nil:
					q.w.log.Warn("loading play queue", "error", err)
				default:
					q.show(queue)
				}
				return false
			})
			if stale || done {
				return
			}

			time.Sleep(tracksPollInterval)
		}
	}()
}

// show replaces the panel contents with queue, keeping the scroll position.
func (q *queuePanel) show(queue *model.PlayQueue) {
	scroll := q.tree.VerticalScrollBar()
	pos := scroll.Value()

	q.tree.Clear()
	if queue == nil || queue.Current == nil {
		q.addGroup("Nothing playing")
		return
	}

	q.addGroup("Now playing")
	current := q.addTrack(*queue.Current)
	bold := current.Font(queueColTitle)
	bold.SetBold(true)
	for col := range 3 {
		current.SetFont(col, bold)
	}

	if len(queue.Queued) > 0 {
		q.addGroup("Next in queue")
		for _, t := range queue.Queued {
			q.addTrack(t)
		}
	}

	if len(queue.Next) > 0 || !queue.Complete {
		heading := "Next from " + q.contextName(queue)
		if queue.Shuffle {
			heading += " (shuffled)"
		}
		q.addGroup(heading)
		for _, t := range queue.Next {
			q.addTrack(t)
		}
		if !queue.Complete {
			more := q.addGroup("More tracks load as playback continues")
			font := more.Font(queueColTitle)
			font.SetBold(false)
			font.SetItalic(true)
			more.SetFont(queueColTitle, font)
		}
	}

	scroll.SetValue(pos)
}

func (q *queuePanel) contextName(queue *model.PlayQueue) string {
	for _, entry := range q.w.entries {
		if entry.uri == queue.ContextURI {
			return entry.name
		}
	}
	if queue.ContextName != "" {
		return queue.ContextName
	}
	return "this context"
}

// addGroup adds a heading row spanning every column.
func (q *queuePanel) addGroup(title string) *qt.QTreeWidgetItem {
	item := qt.NewQTreeWidgetItem2([]string{title})
	item.SetFlags(qt.ItemIsEnabled)
	font := item.Font(queueColTitle)
	font.SetBold(true)
	item.SetFont(queueColTitle, font)
	q.tree.AddTopLevelItem(item)
	item.SetFirstColumnSpanned(true)
	return item
}

func (q *queuePanel) addTrack(t model.Track) *qt.QTreeWidgetItem {
	name, duration := t.Name, ""
	if name == "" {
		name = "…"
	}
	if t.DurationMs > 0 {
		duration = formatDuration(t.DurationMs)
	}

	item := qt.NewQTreeWidgetItem2([]string{name, t.ArtistNames(), duration})
	item.SetData(queueColTitle, int(qt.UserRole), qt.NewQVariant14(t.URI))
	item.SetTextAlignment2(queueColDuration, qt.AlignRight|qt.AlignVCenter)
	q.tree.AddTopLevelItem(item)
	return item
}

// skipTo jumps to the track in item, keeping the play order.
func (q *queuePanel) skipTo(item *qt.QTreeWidgetItem) {
	uri := item.Data(queueColTitle, int(qt.UserRole)).ToString()
	// Headings carry no track, and the first track is the one playing.
	if uri == "" || q.tree.IndexOfTopLevelItem(item) == 1 {
		return
	}

	q.w.command(func(e *engine.Engine, ctx context.Context) error { return e.SkipTo(ctx, uri) })
}
