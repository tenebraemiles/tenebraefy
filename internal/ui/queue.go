package ui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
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

const (
	// queueRefreshDelay coalesces the bursts of events a track change produces
	// into a single refresh without adding noticeable lag.
	queueRefreshDelay = 20 * time.Millisecond
	queueCoverSize    = 44
	// maxQueueDisplayTracks bounds how many upcoming context rows are created
	// in QTreeWidget at once so large playlists render instantaneously on
	// Windows and don't stall startup.
	maxQueueDisplayTracks = 100
)

// queuePanel is the dock showing the currently playing track in a dedicated
// pinned card at the top, clearly separated from the upcoming queue and context
// tracks below.
type queuePanel struct {
	w *Window

	dock *qt.QDockWidget

	// Pinned "Now Playing" header card.
	nowCard     *qt.QFrame
	nowHeading  *qt.QLabel
	nowCover    *qt.QLabel
	nowTitle    *qt.QLabel
	nowArtist   *qt.QLabel
	nowDuration *qt.QLabel
	coverURL    string

	// Upcoming tracks area ("Next in queue" + "Next from <context>").
	upcomingPage  *qt.QWidget
	queuedSection *qt.QWidget
	queuedBanner  *qt.QFrame
	queuedHeading *qt.QLabel
	queuedTree    *qt.QTreeWidget
	nextSection   *qt.QWidget
	nextBanner    *qt.QFrame
	nextHeading   *textMarqueeLabel
	shuffleBadge  *qt.QLabel
	tree          *qt.QTreeWidget
	empty         *qt.QLabel
	stack         *qt.QStackedWidget
	timer         *qt.QTimer

	italicFont *qt.QFont

	// gen is bumped by every refresh, and cancel aborts any active poll loop.
	gen    int
	cancel context.CancelFunc
	last   *model.PlayQueue

	// queuedTracks and nextTracks map top-level row indices in queuedTree and
	// tree to their model.Track for right-click context menus.
	queuedTracks map[int]model.Track
	nextTracks   map[int]model.Track

	// knownTracks caches resolved track metadata by URI (populated from disk
	// cache and previously seen queues) so restored/reshuffled queues display
	// track names immediately on startup without waiting for network batches.
	knownTracks  map[string]model.Track
	loadedCtxURI string
}

func newQueuePanel(w *Window) *queuePanel {
	q := &queuePanel{
		w:            w,
		queuedTracks: make(map[int]model.Track),
		nextTracks:   make(map[int]model.Track),
		knownTracks:  make(map[string]model.Track),
	}

	// --- Pinned "Now Playing" card ---
	q.nowCard = qt.NewQFrame2()
	q.nowCard.SetFrameShape(qt.QFrame__StyledPanel)
	q.nowCard.SetStyleSheet(
		"QFrame { background: palette(alternate-base); border: 1px solid palette(mid); border-radius: 6px; } " +
			"QLabel { background: transparent; border: none; }")

	q.nowHeading = qt.NewQLabel3("NOW PLAYING")
	q.nowHeading.SetStyleSheet("font-size: 8pt; font-weight: bold; color: palette(highlight); letter-spacing: 0.6px;")

	q.nowCover = qt.NewQLabel2()
	q.nowCover.SetFixedSize2(queueCoverSize, queueCoverSize)
	q.nowCover.SetAlignment(qt.AlignCenter)

	q.nowTitle = qt.NewQLabel3("Nothing playing")
	q.nowTitle.SetStyleSheet("font-weight: bold; font-size: 10pt;")
	q.nowTitle.SetSizePolicy2(qt.QSizePolicy__Ignored, qt.QSizePolicy__Preferred)

	q.nowArtist = qt.NewQLabel2()
	q.nowArtist.SetStyleSheet("color: palette(placeholder-text); font-size: 9pt;")
	q.nowArtist.SetSizePolicy2(qt.QSizePolicy__Ignored, qt.QSizePolicy__Preferred)

	q.nowDuration = qt.NewQLabel2()
	q.nowDuration.SetStyleSheet("color: palette(placeholder-text); font-size: 9pt;")
	q.nowDuration.SetAlignment(qt.AlignRight | qt.AlignVCenter)

	nowMeta := qt.NewQVBoxLayout2()
	nowMeta.SetContentsMargins(0, 0, 0, 0)
	nowMeta.SetSpacing(2)
	nowMeta.AddWidget(q.nowTitle.QWidget)
	nowMeta.AddWidget(q.nowArtist.QWidget)

	nowTrackRow := qt.NewQHBoxLayout2()
	nowTrackRow.SetContentsMargins(0, 2, 0, 0)
	nowTrackRow.SetSpacing(10)
	nowTrackRow.AddWidget(q.nowCover.QWidget)
	nowTrackRow.AddLayout2(nowMeta.QLayout, 1)
	nowTrackRow.AddWidget(q.nowDuration.QWidget)

	nowCardLayout := qt.NewQVBoxLayout2()
	nowCardLayout.SetContentsMargins(10, 8, 10, 10)
	nowCardLayout.SetSpacing(4)
	nowCardLayout.AddWidget(q.nowHeading.QWidget)
	nowCardLayout.AddLayout(nowTrackRow.QLayout)
	q.nowCard.SetLayout(nowCardLayout.QLayout)

	configureQueueTree := func(t *qt.QTreeWidget, tracks *map[int]model.Track) {
		t.SetColumnCount(3)
		t.SetHeaderLabels([]string{"Title", "Artist", "Duration"})
		t.SetRootIsDecorated(false)
		t.SetIndentation(0)
		t.SetUniformRowHeights(true)
		t.SetAlternatingRowColors(false)
		t.SetFrameShape(qt.QFrame__NoFrame)
		t.SetContextMenuPolicy(qt.CustomContextMenu)
		t.SetStyleSheet(
			"QTreeWidget { background: transparent; border: none; } " +
				"QTreeWidget::item { padding: 4px 2px; border-radius: 3px; } " +
				"QTreeWidget::item:hover { background: palette(alternate-base); }")
		h := t.Header()
		h.SetStretchLastSection(false)
		h.SetMinimumSectionSize(44)
		h.SetSectionResizeMode(qt.QHeaderView__Interactive)
		h.ResizeSection(queueColTitle, 130)
		h.ResizeSection(queueColArtist, 100)
		h.ResizeSection(queueColDuration, 68)
		t.OnItemDoubleClicked(func(item *qt.QTreeWidgetItem, _ int) { q.skipTo(item) })
		t.OnCustomContextMenuRequested(func(pos *qt.QPoint) {
			item := t.ItemAt(pos)
			if item == nil {
				return
			}
			idx := t.IndexOfTopLevelItem(item)
			if tr, ok := (*tracks)[idx]; ok {
				w.showTrackContextMenu(tr, "", -1, t.Viewport().MapToGlobalWithQPoint(pos))
			}
		})
	}

	// --- "Next in queue" section (visible only when user has queued tracks) ---
	q.queuedBanner = qt.NewQFrame2()
	q.queuedHeading = qt.NewQLabel3("NEXT IN QUEUE")
	q.queuedHeading.SetSizePolicy2(qt.QSizePolicy__Ignored, qt.QSizePolicy__Preferred)
	qbLayout := qt.NewQHBoxLayout2()
	qbLayout.SetContentsMargins(8, 5, 8, 5)
	qbLayout.AddWidget2(q.queuedHeading.QWidget, 1)
	q.queuedBanner.SetLayout(qbLayout.QLayout)

	q.queuedTree = qt.NewQTreeWidget2()
	configureQueueTree(q.queuedTree, &q.queuedTracks)
	q.queuedTree.SetHeaderHidden(true)

	q.queuedSection = qt.NewQWidget2()
	qsLayout := qt.NewQVBoxLayout2()
	qsLayout.SetContentsMargins(0, 0, 0, 4)
	qsLayout.SetSpacing(4)
	qsLayout.AddWidget(q.queuedBanner.QWidget)
	qsLayout.AddWidget(q.queuedTree.QWidget)
	q.queuedSection.SetLayout(qsLayout.QLayout)
	q.queuedSection.SetVisible(false)

	// --- "Next from <context>" section (colored banner ABOVE Title/Artist/Duration) ---
	q.nextBanner = qt.NewQFrame2()
	q.nextHeading = newTextMarqueeLabel("NEXT UP", 8, true, 0.6, 36, "#2ecc71")

	q.shuffleBadge = qt.NewQLabel3("SHUFFLED")
	q.shuffleBadge.SetStyleSheet("font-size: 7.5pt; font-weight: bold; color: palette(placeholder-text); letter-spacing: 0.4px;")
	q.shuffleBadge.SetVisible(false)

	nbLayout := qt.NewQHBoxLayout2()
	nbLayout.SetContentsMargins(8, 5, 8, 5)
	nbLayout.SetSpacing(6)
	nbLayout.AddWidget2(q.nextHeading.widget, 1)
	nbLayout.AddWidget(q.shuffleBadge.QWidget)
	q.nextBanner.SetLayout(nbLayout.QLayout)

	q.tree = qt.NewQTreeWidget2()
	configureQueueTree(q.tree, &q.nextTracks)

	// Keep column widths synchronized when the user resizes Title, Artist, or Duration.
	syncingCols := false
	syncHeader := func(src, dst *qt.QHeaderView) {
		src.OnSectionResized(func(idx, _, newSize int) {
			if syncingCols {
				return
			}
			syncingCols = true
			dst.ResizeSection(idx, newSize)
			syncingCols = false
			w.scheduleSaveLayout()
		})
	}
	syncHeader(q.tree.Header(), q.queuedTree.Header())
	syncHeader(q.queuedTree.Header(), q.tree.Header())

	q.nextSection = qt.NewQWidget2()
	nsLayout := qt.NewQVBoxLayout2()
	nsLayout.SetContentsMargins(0, 0, 0, 0)
	nsLayout.SetSpacing(4)
	nsLayout.AddWidget(q.nextBanner.QWidget)
	nsLayout.AddWidget2(q.tree.QWidget, 1)
	q.nextSection.SetLayout(nsLayout.QLayout)

	q.upcomingPage = qt.NewQWidget2()
	upLayout := qt.NewQVBoxLayout2()
	upLayout.SetContentsMargins(0, 0, 0, 0)
	upLayout.SetSpacing(6)
	upLayout.AddWidget(q.queuedSection)
	upLayout.AddWidget2(q.nextSection, 1)
	q.upcomingPage.SetLayout(upLayout.QLayout)

	baseFont := q.tree.Font()
	q.italicFont = qt.NewQFont5(baseFont)
	q.italicFont.SetItalic(true)

	q.empty = qt.NewQLabel3("No upcoming tracks")
	q.empty.SetAlignment(qt.AlignCenter)
	q.empty.SetWordWrap(true)
	q.empty.SetStyleSheet("color: palette(placeholder-text); padding: 16px;")

	q.stack = qt.NewQStackedWidget2()
	q.stack.AddWidget(q.upcomingPage)
	q.stack.AddWidget(q.empty.QWidget)

	sep := qt.NewQFrame2()
	sep.SetFrameShape(qt.QFrame__HLine)
	sep.SetFrameShadow(qt.QFrame__Sunken)

	container := qt.NewQWidget2()
	layout := qt.NewQVBoxLayout2()
	layout.SetContentsMargins(8, 8, 8, 8)
	layout.SetSpacing(8)
	layout.AddWidget(q.nowCard.QWidget)
	layout.AddWidget(sep.QWidget)
	layout.AddWidget2(q.stack.QWidget, 1)
	container.SetLayout(layout.QLayout)

	q.dock = qt.NewQDockWidget2("Playing Now")
	// Set objectName via Qt's Q_PROPERTY so QMainWindow::SaveState/RestoreState
	// identifies this dock without hitting MIQT's temporary QAnyStringView wrapper.
	dockName := qt.NewQVariant14("playingNowDock")
	q.dock.SetProperty("objectName", dockName)
	dockName.Delete()
	q.dock.SetWidget(container)
	q.dock.SetMinimumWidth(320)
	q.dock.OnVisibilityChanged(func(visible bool) {
		if visible {
			q.refresh()
		} else {
			q.stop()
		}
		w.scheduleSaveLayout()
	})

	q.timer = qt.NewQTimer2(q.dock.QObject)
	q.timer.SetSingleShot(true)
	q.timer.OnTimeout(q.fetch)

	q.applyThemeColors()
	q.showEmpty()
	return q
}

func (q *queuePanel) columnWidths() []int {
	h := q.tree.Header()
	return []int{
		h.SectionSize(queueColTitle),
		h.SectionSize(queueColArtist),
		h.SectionSize(queueColDuration),
	}
}

func (q *queuePanel) applyColumnWidths(widths []int) {
	if len(widths) < 3 {
		return
	}
	for col := 0; col < 3; col++ {
		if widths[col] >= 44 {
			q.tree.Header().ResizeSection(col, widths[col])
			q.queuedTree.Header().ResizeSection(col, widths[col])
		}
	}
}

func (q *queuePanel) applyThemeColors() {
	pal := qt.QApplication_Palette(nil)
	if pal == nil {
		pal = q.nowCard.Palette()
	}
	darkTheme := pal.ColorWithCr(qt.QPalette__Window).Lightness() < 128
	queuedAccent := "#b87a00"
	nextAccent := "#1e874b"
	if darkTheme {
		queuedAccent = "#f0b429"
		nextAccent = "#2ecc71"
	}
	q.queuedBanner.SetStyleSheet(fmt.Sprintf(
		"QFrame { background: palette(alternate-base); border: none; border-left: 3px solid %s; border-radius: 4px; } "+
			"QLabel { background: transparent; border: none; }",
		queuedAccent))
	q.queuedHeading.SetStyleSheet(fmt.Sprintf(
		"font-size: 8pt; font-weight: bold; color: %s; letter-spacing: 0.6px;",
		queuedAccent))
	q.nextBanner.SetStyleSheet(fmt.Sprintf(
		"QFrame { background: palette(alternate-base); border: none; border-left: 3px solid %s; border-radius: 4px; } "+
			"QLabel { background: transparent; border: none; }",
		nextAccent))
	q.nextHeading.setColorHex(nextAccent)
}

func (q *queuePanel) setWindowVisible(visible bool) {
	if q.nextHeading != nil {
		q.nextHeading.setPaused(!visible)
	}
}

func (q *queuePanel) refreshTheme() {
	q.applyThemeColors()
	pal := q.tree.Palette()
	mutedBrush := qt.NewQBrush3(pal.ColorWithCr(qt.QPalette__PlaceholderText))
	defer mutedBrush.Delete()
	for _, tree := range []*qt.QTreeWidget{q.queuedTree, q.tree} {
		count := tree.TopLevelItemCount()
		for i := 0; i < count; i++ {
			item := tree.TopLevelItem(i)
			if item == nil {
				continue
			}
			if q.last != nil && tree == q.tree && i == count-1 &&
				queueFooterText(q.last.Complete, max(0, len(q.last.Next)-maxQueueDisplayTracks)) != "" {
				item.SetForeground(queueColTitle, mutedBrush)
			}
			item.SetForeground(queueColArtist, mutedBrush)
			item.SetForeground(queueColDuration, mutedBrush)
		}
	}
}

func (q *queuePanel) showEmpty() {
	q.coverURL = ""
	q.nowCover.Clear()
	q.nowCover.SetVisible(false)
	q.nowHeading.SetText("NOW PLAYING")
	q.nowTitle.SetText("Nothing playing")
	q.nowArtist.SetText("Pick a song or playlist to start listening")
	q.nowDuration.SetText("")
	q.queuedTree.Clear()
	q.tree.Clear()
	clear(q.queuedTracks)
	clear(q.nextTracks)
	q.queuedSection.SetVisible(false)
	q.nextSection.SetVisible(false)
	q.stack.SetCurrentWidget(q.empty.QWidget)
}

func (q *queuePanel) setCurrentTrack(t model.Track) {
	name := t.Name
	if name == "" {
		name = "…"
	}
	q.nowTitle.SetText(name)
	q.nowArtist.SetText(t.ArtistNames())
	if t.DurationMs > 0 {
		q.nowDuration.SetText(formatDuration(t.DurationMs))
	} else {
		q.nowDuration.SetText("")
	}

	if t.CoverURL == "" {
		q.coverURL = ""
		q.nowCover.Clear()
		q.nowCover.SetVisible(false)
		return
	}
	q.nowCover.SetVisible(true)
	if t.CoverURL == q.coverURL {
		return
	}
	q.coverURL = t.CoverURL
	q.nowCover.Clear()
	url := t.CoverURL
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		data, err := q.w.covers.get(ctx, url)
		if err != nil {
			return
		}
		mainthread.Start(func() {
			if q.coverURL != url || q.w.quitting {
				return
			}
			q.setCoverBytes(data)
		})
	}()
}

func (q *queuePanel) setCoverBytes(data []byte) {
	pix := qt.NewQPixmap()
	defer pix.Delete()
	if !pix.LoadFromDataWithData(data) {
		return
	}
	dpr := q.nowCover.DevicePixelRatioF()
	if dpr <= 0 {
		dpr = 1
	}
	px := max(int(float64(queueCoverSize)*dpr+0.5), 1)
	scaled := pix.Scaled3(px, px, qt.KeepAspectRatio, qt.SmoothTransformation)
	scaled.SetDevicePixelRatio(dpr)
	q.nowCover.SetPixmap(scaled)
	q.nowCover.SetVisible(true)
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
				if visibleQueueResolved(queue) {
					resolved = true
				}
			}

			done := (err != nil && !errors.Is(err, daemon.ErrSuperseded)) ||
				resolved || attempt >= tracksPollLimit || stalled >= tracksPollStallLimit
			mainthread.Start(func() {
				if q.gen != gen || q.w.engine != e || q.w.quitting {
					return
				}
				switch {
				case errors.Is(err, daemon.ErrNoSession):
					// Not logged in yet; logging in refreshes the panel.
				case errors.Is(err, daemon.ErrSuperseded):
					// Context changed while polling; retry shortly or on the next queue event.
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
					if visibleQueueResolved(queue) {
						q.stop()
					}
				}
			})
			if done {
				return
			}

			timer := time.NewTimer(queuePollDelay(attempt))
			select {
			case <-pollCtx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}()
}

// queuePollDelay uses short initial intervals so the Playing Now panel updates
// as soon as the daemon's fast-path metadata batch arrives, then backs off to
// 1 s for long background tail sweeps.
func queuePollDelay(attempt int) time.Duration {
	switch attempt {
	case 0:
		return 120 * time.Millisecond
	case 1:
		return 200 * time.Millisecond
	case 2:
		return 350 * time.Millisecond
	case 3:
		return 600 * time.Millisecond
	default:
		return tracksPollInterval
	}
}

// show replaces or updates the panel contents with queue, keeping the scroll
// position and updating existing tree rows in-place when only metadata filled in.
func (q *queuePanel) show(queue *model.PlayQueue) {
	if queue != nil {
		q.warmContextCache(queue.ContextURI)
		q.hydrateFromLocal(queue)
		q.rememberResolved(queue)
	}
	if samePlayQueue(q.last, queue) {
		return
	}
	prev := q.last
	q.last = queue

	if queue == nil || queue.Current == nil {
		q.showEmpty()
		return
	}

	q.nowHeading.SetText("NOW PLAYING")
	q.setCurrentTrack(*queue.Current)

	scroll := q.tree.VerticalScrollBar()
	pos := scroll.Value()

	q.queuedTree.SetUpdatesEnabled(false)
	q.tree.SetUpdatesEnabled(false)
	defer func() {
		q.queuedTree.SetUpdatesEnabled(true)
		q.tree.SetUpdatesEnabled(true)
	}()

	pal := q.tree.Palette()
	mutedBrush := qt.NewQBrush3(pal.ColorWithCr(qt.QPalette__PlaceholderText))
	defer mutedBrush.Delete()

	hasQueued := len(queue.Queued) > 0
	hasNext := len(queue.Next) > 0 || !queue.Complete

	var prevQueued, prevNext []model.Track
	prevComplete := true
	if prev != nil {
		prevQueued = prev.Queued
		prevNext = prev.Next
		prevComplete = prev.Complete
	}

	q.queuedSection.SetVisible(hasQueued)
	if hasQueued {
		q.queuedHeading.SetText(fmt.Sprintf("NEXT IN QUEUE (%d)", len(queue.Queued)))
		// Show column header on the queued list only when there is no "Next from"
		// list below it, so columns remain resizable without duplicating headers.
		q.queuedTree.SetHeaderHidden(hasNext)
		q.syncTrackTree(q.queuedTree, q.queuedTracks, prevQueued, queue.Queued, true, true, 0, 0, mutedBrush)
		if hasNext {
			const rowH = 28
			h := min(len(queue.Queued)*rowH+4, 132)
			q.queuedTree.SetMaximumHeight(h)
			q.queuedTree.SetMinimumHeight(min(h, rowH+4))
		} else {
			q.queuedTree.SetMinimumHeight(0)
			q.queuedTree.SetMaximumHeight(16777215)
		}
	} else if len(prevQueued) > 0 {
		q.queuedTree.Clear()
		clear(q.queuedTracks)
	}

	q.nextSection.SetVisible(hasNext)
	if hasNext {
		heading := "NEXT FROM " + strings.ToUpper(q.contextName(queue))
		q.nextHeading.setText(heading)
		q.shuffleBadge.SetVisible(queue.Shuffle)
		visiblePrevNext := sliceCap(prevNext, maxQueueDisplayTracks)
		visibleNext := sliceCap(queue.Next, maxQueueDisplayTracks)
		hiddenCount := max(0, len(queue.Next)-len(visibleNext))
		prevHiddenCount := max(0, len(prevNext)-len(visiblePrevNext))
		q.syncTrackTree(q.tree, q.nextTracks, visiblePrevNext, visibleNext, queue.Complete, prevComplete, hiddenCount, prevHiddenCount, mutedBrush)
	} else if len(prevNext) > 0 || !prevComplete {
		q.tree.Clear()
		clear(q.nextTracks)
	}

	if hasQueued || hasNext {
		q.stack.SetCurrentWidget(q.upcomingPage)
		scroll.SetValue(pos)
	} else {
		q.stack.SetCurrentWidget(q.empty.QWidget)
	}
}

// syncTrackTree updates rows in-place when the URI order is unchanged, or
// rebuilds the tree when tracks were added, removed, or reordered.
func (q *queuePanel) syncTrackTree(tree *qt.QTreeWidget, trackMap map[int]model.Track, prev, next []model.Track, complete, prevComplete bool, hiddenCount, prevHiddenCount int, mutedBrush *qt.QBrush) {
	footerText := queueFooterText(complete, hiddenCount)
	prevFooterText := queueFooterText(prevComplete, prevHiddenCount)

	expectedCount := len(next)
	if footerText != "" {
		expectedCount++
	}
	if sameTrackURIs(prev, next) && footerText == prevFooterText && tree.TopLevelItemCount() == expectedCount {
		for i, t := range next {
			if sameTrackRow(prev[i], t) {
				continue
			}
			item := tree.TopLevelItem(i)
			if item == nil {
				continue
			}
			name, duration := formatQueueRow(t)
			item.SetText(queueColTitle, name)
			item.SetText(queueColArtist, t.ArtistNames())
			item.SetText(queueColDuration, duration)
			trackMap[i] = t
		}
		return
	}

	tree.Clear()
	clear(trackMap)
	for _, t := range next {
		q.addTrackTo(tree, trackMap, t, mutedBrush)
	}
	if footerText != "" {
		more := qt.NewQTreeWidgetItem2([]string{footerText})
		more.SetFlags(qt.ItemIsEnabled)
		more.SetFont(queueColTitle, q.italicFont)
		more.SetForeground(queueColTitle, mutedBrush)
		tree.AddTopLevelItem(more)
		more.SetFirstColumnSpanned(true)
	}
}

func queueFooterText(complete bool, hiddenCount int) string {
	switch {
	case hiddenCount > 0 && !complete:
		return fmt.Sprintf("…and %d+ more tracks", hiddenCount)
	case hiddenCount > 0:
		return fmt.Sprintf("…and %d more tracks", hiddenCount)
	case !complete:
		return "More tracks load as playback continues…"
	default:
		return ""
	}
}

func sliceCap(tracks []model.Track, limit int) []model.Track {
	if len(tracks) <= limit {
		return tracks
	}
	return tracks[:limit]
}

// warmContextCache loads cached track metadata for contextURI from the local
// library store off the UI thread once per context so Playing Now resolves
// instantly without blocking window startup.
func (q *queuePanel) warmContextCache(contextURI string) {
	if contextURI == "" || contextURI == q.loadedCtxURI || q.w.libStore == nil || q.w.username == "" {
		return
	}
	q.loadedCtxURI = contextURI
	store, user := q.w.libStore, q.w.username
	go func() {
		cached, ok := store.Tracks(user, contextURI)
		if !ok || len(cached) == 0 {
			return
		}
		mainthread.Start(func() {
			if q.w.quitting {
				return
			}
			for _, t := range cached {
				if t.URI != "" && t.Name != "" {
					q.knownTracks[t.URI] = t
				}
			}
			// If the currently displayed queue still has unresolved rows from
			// this context, re-apply immediately with the newly warmed cache.
			if q.last != nil && q.last.ContextURI == contextURI && !visibleQueueResolved(q.last) {
				cp := *q.last
				cp.Queued = slices.Clone(q.last.Queued)
				cp.Next = slices.Clone(q.last.Next)
				q.show(&cp)
			}
		})
	}()
}

func (q *queuePanel) rememberTracks(tracks []model.Track) {
	if len(tracks) == 0 {
		return
	}
	if len(q.knownTracks)+len(tracks) > 4000 {
		clear(q.knownTracks)
	}
	for _, t := range tracks {
		if t.URI != "" && t.Name != "" {
			q.knownTracks[t.URI] = t
		}
	}
}

func (q *queuePanel) rememberResolved(queue *model.PlayQueue) {
	if queue == nil {
		return
	}
	// Keep knownTracks bounded so long listening sessions don't grow unbounded.
	if len(q.knownTracks) > 4000 {
		clear(q.knownTracks)
	}
	if queue.Current != nil && queue.Current.URI != "" && queue.Current.Name != "" {
		q.knownTracks[queue.Current.URI] = *queue.Current
	}
	for _, t := range queue.Queued {
		if t.URI != "" && t.Name != "" {
			q.knownTracks[t.URI] = t
		}
	}
	for _, t := range sliceCap(queue.Next, maxQueueDisplayTracks) {
		if t.URI != "" && t.Name != "" {
			q.knownTracks[t.URI] = t
		}
	}
}

// hydrateFromLocal fills in any tracks whose metadata has not been resolved by
// the daemon yet using tracks already loaded in the UI (active playlist, Home,
// Search, Album, or Artist views), eliminating "..." placeholders on start.
func (q *queuePanel) hydrateFromLocal(queue *model.PlayQueue) {
	needsLookup := queue.Current != nil && queue.Current.Name == ""
	if !needsLookup {
		for _, t := range queue.Queued {
			if t.Name == "" {
				needsLookup = true
				break
			}
		}
	}
	visibleNext := sliceCap(queue.Next, maxQueueDisplayTracks)
	if !needsLookup {
		for _, t := range visibleNext {
			if t.Name == "" {
				needsLookup = true
				break
			}
		}
	}
	if !needsLookup {
		return
	}

	var uiOverlay map[string]model.Track
	buildOverlay := func() {
		if uiOverlay != nil {
			return
		}
		uiOverlay = make(map[string]model.Track, len(q.w.rawTracks)+32)
		addSlice := func(tracks []model.Track) {
			for _, t := range tracks {
				if t.URI != "" && t.Name != "" {
					if _, ok := uiOverlay[t.URI]; !ok {
						uiOverlay[t.URI] = t
					}
				}
			}
		}
		if q.w.np != nil && q.w.np.track.URI != "" && q.w.np.track.Name != "" {
			uiOverlay[q.w.np.track.URI] = q.w.np.track
		}
		addSlice(q.w.rawTracks)
		if q.w.homePage != nil {
			addSlice(q.w.homePage.recentTracks)
			addSlice(q.w.homePage.topTracks)
		}
		if q.w.albumPage != nil && q.w.albumPage.detail != nil {
			addSlice(q.w.albumPage.detail.Tracks)
		}
		if q.w.artistPage != nil && q.w.artistPage.detail != nil {
			addSlice(q.w.artistPage.detail.TopTracks)
		}
		if q.w.searchPage != nil && q.w.searchPage.results != nil {
			addSlice(q.w.searchPage.results.Tracks)
		}
	}

	lookupTrack := func(uri string) (model.Track, bool) {
		if t, ok := q.knownTracks[uri]; ok {
			return t, true
		}
		buildOverlay()
		t, ok := uiOverlay[uri]
		return t, ok
	}

	if queue.Current != nil && queue.Current.Name == "" {
		if t, ok := lookupTrack(queue.Current.URI); ok {
			cp := t
			queue.Current = &cp
		}
	}
	for i := range queue.Queued {
		if queue.Queued[i].Name == "" {
			if t, ok := lookupTrack(queue.Queued[i].URI); ok {
				queue.Queued[i] = t
			}
		}
	}
	for i := range visibleNext {
		if queue.Next[i].Name == "" {
			if t, ok := lookupTrack(queue.Next[i].URI); ok {
				queue.Next[i] = t
			}
		}
	}
}

func formatQueueRow(t model.Track) (name, duration string) {
	name = t.Name
	if name == "" {
		name = "…"
	}
	if t.DurationMs > 0 {
		duration = formatDuration(t.DurationMs)
	}
	return name, duration
}

func sameTrackURIs(a, b []model.Track) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].URI != b[i].URI {
			return false
		}
	}
	return true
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

func (q *queuePanel) addTrackTo(tree *qt.QTreeWidget, trackMap map[int]model.Track, t model.Track, mutedBrush *qt.QBrush) *qt.QTreeWidgetItem {
	name, duration := formatQueueRow(t)

	item := qt.NewQTreeWidgetItem2([]string{name, t.ArtistNames(), duration})
	v := qt.NewQVariant14(t.URI)
	item.SetData(queueColTitle, int(qt.UserRole), v)
	v.Delete()
	item.SetForeground(queueColArtist, mutedBrush)
	item.SetForeground(queueColDuration, mutedBrush)
	item.SetTextAlignment2(queueColDuration, qt.AlignRight|qt.AlignVCenter)
	tree.AddTopLevelItem(item)
	trackMap[tree.IndexOfTopLevelItem(item)] = t
	return item
}

// skipTo jumps to the upcoming track in item, keeping the play order.
func (q *queuePanel) skipTo(item *qt.QTreeWidgetItem) {
	uri := item.Data(queueColTitle, int(qt.UserRole)).ToString()
	if uri == "" {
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
	for _, t := range sliceCap(q.Next, maxQueueDisplayTracks) {
		if t.Name != "" {
			n++
		}
	}
	return n
}

func visibleQueueResolved(q *model.PlayQueue) bool {
	if q == nil {
		return true
	}
	if q.Current != nil && q.Current.Name == "" {
		return false
	}
	for _, t := range q.Queued {
		if t.Name == "" {
			return false
		}
	}
	for _, t := range sliceCap(q.Next, maxQueueDisplayTracks) {
		if t.Name == "" {
			return false
		}
	}
	return true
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
		a.CoverURL == b.CoverURL &&
		slices.Equal(a.Artists, b.Artists)
}
