package ui

import (
	"context"
	"errors"
	"slices"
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

	boldFont   *qt.QFont
	italicFont *qt.QFont

	// gen is bumped by every refresh, and cancel aborts any active poll loop.
	gen    int
	cancel context.CancelFunc
	last   *model.PlayQueue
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

	baseFont := q.tree.Font()
	q.boldFont = qt.NewQFont5(baseFont)
	q.boldFont.SetBold(true)
	q.italicFont = qt.NewQFont5(baseFont)
	q.italicFont.SetItalic(true)

	q.dock = qt.NewQDockWidget2("Playing Now")
	q.dock.SetWidget(q.tree.QWidget)
	q.dock.SetMinimumWidth(320)
	q.dock.OnVisibilityChanged(func(visible bool) {
		if visible {
			q.refresh()
		} else {
			q.stop()
		}
	})

	q.timer = qt.NewQTimer2(q.dock.QObject)
	q.timer.SetSingleShot(true)
	q.timer.OnTimeout(q.fetch)

	return q
}

// stop cancels any scheduled or running play-queue poll.
func (q *queuePanel) stop() {
	q.timer.Stop()
	q.gen++
	if q.cancel != nil {
		q.cancel()
		q.cancel = nil
	}
}

// refresh schedules a reload of the play queue.
func (q *queuePanel) refresh() {
	q.timer.Start(int(queueRefreshDelay.Milliseconds()))
}

// fetch loads the play queue, polling until the engine has resolved the
// metadata of every track. It does nothing while the panel is hidden; showing
// it refreshes it.
func (q *queuePanel) fetch() {
	q.stop()
	e := q.w.engine
	if e == nil {
		q.show(nil)
		return
	}
	if !q.dock.IsVisible() {
		return
	}

	gen := q.gen
	pollCtx, cancel := context.WithCancel(context.Background())
	q.cancel = cancel

	go func() {
		defer cancel()
		lastResolved, stalled := -1, 0

		for attempt := 0; ; attempt++ {
			reqCtx, reqCancel := context.WithTimeout(pollCtx, listTimeout)
			queue, resolved, err := e.PlayQueue(reqCtx)
			reqCancel()
			if pollCtx.Err() != nil {
				return
			}

			if err == nil && queue != nil {
				count := countQueueMetadata(queue)
				if count == lastResolved {
					stalled++
				} else {
					lastResolved, stalled = count, 0
				}
			}

			done := err != nil || resolved || attempt >= tracksPollLimit || stalled >= tracksPollStallLimit
			mainthread.Start(func() {
				if q.gen != gen || q.w.engine != e || q.w.quitting {
					return
				}
				switch {
				case errors.Is(err, daemon.ErrNoSession):
					// Not logged in yet; logging in refreshes the panel.
				case err != nil:
					q.w.log.Warn("loading play queue", "error", err)
				default:
					if q.w.restoringSession && (queue == nil || queue.Current == nil) {
						return
					}
					q.show(queue)
					if queue != nil && queue.Current != nil {
						q.w.scheduleSavePlaybackSession()
					}
				}
			})
			if done {
				return
			}

			timer := time.NewTimer(tracksPollInterval)
			select {
			case <-pollCtx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}()
}

// show replaces the panel contents with queue, keeping the scroll position.
func (q *queuePanel) show(queue *model.PlayQueue) {
	if samePlayQueue(q.last, queue) {
		return
	}
	q.last = queue

	scroll := q.tree.VerticalScrollBar()
	pos := scroll.Value()

	q.tree.SetUpdatesEnabled(false)
	defer q.tree.SetUpdatesEnabled(true)

	q.tree.Clear()
	if queue == nil || queue.Current == nil {
		q.addGroup("Nothing playing")
		return
	}

	q.addGroup("Now playing")
	current := q.addTrack(*queue.Current)
	for col := range 3 {
		current.SetFont(col, q.boldFont)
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
			more.SetFont(queueColTitle, q.italicFont)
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
	item.SetFont(queueColTitle, q.boldFont)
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
	v := qt.NewQVariant14(t.URI)
	item.SetData(queueColTitle, int(qt.UserRole), v)
	v.Delete()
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

func countQueueMetadata(q *model.PlayQueue) int {
	n := 0
	if q.Current != nil && q.Current.Name != "" {
		n++
	}
	for _, t := range q.Queued {
		if t.Name != "" {
			n++
		}
	}
	for _, t := range q.Next {
		if t.Name != "" {
			n++
		}
	}
	return n
}

func samePlayQueue(a, b *model.PlayQueue) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.ContextURI != b.ContextURI || a.ContextName != b.ContextName ||
		a.Shuffle != b.Shuffle || a.Complete != b.Complete {
		return false
	}
	if (a.Current == nil) != (b.Current == nil) {
		return false
	}
	if a.Current != nil && !sameTrackRow(*a.Current, *b.Current) {
		return false
	}
	if len(a.Queued) != len(b.Queued) || len(a.Next) != len(b.Next) {
		return false
	}
	for i := range a.Queued {
		if !sameTrackRow(a.Queued[i], b.Queued[i]) {
			return false
		}
	}
	for i := range a.Next {
		if !sameTrackRow(a.Next[i], b.Next[i]) {
			return false
		}
	}
	return true
}

func sameTrackRow(a, b model.Track) bool {
	return a.URI == b.URI &&
		a.Name == b.Name &&
		a.Album == b.Album &&
		a.DurationMs == b.DurationMs &&
		slices.Equal(a.Artists, b.Artists)
}
