package ui

import (
	"context"
	"strings"
	"sync"
	"time"

	qt "github.com/mappu/miqt/qt6"
	"github.com/mappu/miqt/qt6/mainthread"
)

const (
	cardIconSize     = 136
	cardGridWidth    = 166
	cardGridHeight   = 206
	cardFetchWorkers = 10
)

type gridItem struct {
	title    string
	subtitle string
	imageURL string
	circular bool
}

// cardGrid renders a responsive grid of graphical cover-art or circular artist
// portrait cards using QListWidget in IconMode, loading artwork lazily and
// concurrently with bounded workers.
type cardGrid struct {
	w    *Window
	list *qt.QListWidget

	items       []gridItem
	active      bool
	populated   bool
	gen         int
	cancel      context.CancelFunc
	lastLeftPad int

	onActivate    func(row int)
	onContextMenu func(row int, globalPos *qt.QPoint)
}

func newCardGrid(w *Window) *cardGrid {
	g := &cardGrid{
		w:    w,
		list: qt.NewQListWidget2(),
	}

	g.list.SetViewMode(qt.QListView__IconMode)
	g.list.SetResizeMode(qt.QListView__Adjust)
	g.list.SetMovement(qt.QListView__Static)
	g.list.SetWrapping(true)
	g.list.SetWordWrap(true)
	g.list.SetUniformItemSizes(true)
	g.list.SetTextElideMode(qt.ElideRight)
	g.list.SetSelectionMode(qt.QAbstractItemView__SingleSelection)
	g.list.SetFrameShape(qt.QFrame__NoFrame)
	g.list.SetContextMenuPolicy(qt.CustomContextMenu)

	iconSz := qt.NewQSize2(cardIconSize, cardIconSize)
	g.list.SetIconSize(iconSz)
	iconSz.Delete()
	gridSz := qt.NewQSize2(cardGridWidth, cardGridHeight)
	g.list.SetGridSize(gridSz)
	gridSz.Delete()

	g.list.SetStyleSheet(
		"QListWidget { background: transparent; border: none; } " +
			"QListWidget::item { padding: 8px; border-radius: 8px; } " +
			"QListWidget::item:hover { background: palette(alternate-base); }")

	g.list.OnItemDoubleClicked(func(item *qt.QListWidgetItem) {
		if g.onActivate != nil {
			row := g.list.Row(item)
			if row >= 0 && row < len(g.items) {
				g.onActivate(row)
			}
		}
	})
	g.list.OnCustomContextMenuRequested(func(pos *qt.QPoint) {
		if g.onContextMenu == nil {
			return
		}
		item := g.list.ItemAt(pos)
		if item == nil {
			return
		}
		row := g.list.Row(item)
		if row >= 0 && row < len(g.items) {
			g.onContextMenu(row, g.list.Viewport().MapToGlobalWithQPoint(pos))
		}
	})
	g.list.OnResizeEvent(func(super func(e *qt.QResizeEvent), e *qt.QResizeEvent) {
		super(e)
		g.updateCentering()
	})
	g.list.OnShowEvent(func(super func(e *qt.QShowEvent), e *qt.QShowEvent) {
		super(e)
		g.updateCentering()
	})
	if vsb := g.list.VerticalScrollBar(); vsb != nil {
		vsb.OnRangeChanged(func(min, max int) {
			g.updateCentering()
		})
	}

	return g
}

// updateCentering horizontally centers the grid columns inside the list
// viewport using a dynamic left viewport margin while keeping the vertical
// scrollbar flush against the right edge.
func (g *cardGrid) updateCentering() {
	if !g.list.IsVisible() {
		return
	}
	listW := g.list.Width()
	sbReserve := 16
	sbVis := false
	if vsb := g.list.VerticalScrollBar(); vsb != nil {
		if vsb.IsVisible() {
			sbVis = true
			if w := vsb.Width(); w > 0 {
				sbReserve = w
			}
		} else if sh := vsb.SizeHint(); sh != nil && sh.Width() > 0 {
			sbReserve = sh.Width()
		}
	}
	pad := gridLeftPadding(listW, sbReserve, sbVis, len(g.items))
	if pad == g.lastLeftPad {
		return
	}
	g.lastLeftPad = pad
	g.list.SetViewportMargins(pad, 0, 0, 0)
}

// gridLeftPadding computes the left viewport margin that horizontally centers
// the grid columns. QListView in IconMode reserves vertical scrollbar width
// (sbReserve) when computing column breaks even while the scrollbar is hidden,
// so column count and the maximum non-wrapping margin are derived from
// layoutWidth = listWidth - sbReserve, while visual centering targets
// visibleWidth (listWidth when the scrollbar is hidden, layoutWidth when shown).
func gridLeftPadding(listWidth, sbReserve int, sbVisible bool, itemCount int) int {
	// Include a small safety slack so Qt's internal IconMode layout never
	// wraps the last column due to 1-2px style/frame rounding.
	const qtLayoutSlack = 4
	layoutWidth := listWidth - sbReserve - qtLayoutSlack
	if itemCount <= 0 || layoutWidth <= cardGridWidth {
		return 0
	}
	cols := layoutWidth / cardGridWidth
	if cols > itemCount {
		cols = itemCount
	}
	if cols <= 0 {
		return 0
	}
	rowWidth := cols * cardGridWidth
	visibleWidth := listWidth
	if sbVisible {
		visibleWidth = listWidth - sbReserve
	}
	idealPad := (visibleWidth - rowWidth) / 2
	maxSafePad := layoutWidth - rowWidth
	pad := min(idealPad, maxSafePad)
	if pad < 0 {
		return 0
	}
	return pad
}

func (g *cardGrid) stopFetches() {
	g.gen++
	if g.cancel != nil {
		g.cancel()
		g.cancel = nil
	}
}

func (g *cardGrid) setActive(active bool) {
	if g.active == active {
		return
	}
	g.active = active
	if active {
		if !g.populated {
			g.render()
		}
		g.updateCentering()
	} else {
		g.stopFetches()
	}
}

func (g *cardGrid) clear() {
	g.stopFetches()
	g.items = nil
	g.populated = false
	g.list.Clear()
	g.updateCentering()
}

func (g *cardGrid) setItems(items []gridItem) {
	g.stopFetches()
	g.items = items
	g.populated = false
	if g.active {
		g.render()
	} else {
		g.list.Clear()
	}
}

func (g *cardGrid) render() {
	g.stopFetches()
	g.populated = true
	gen := g.gen

	dpr := g.list.DevicePixelRatioF()
	if dpr <= 0 {
		dpr = 1
	}

	g.list.SetUpdatesEnabled(false)
	g.list.Clear()

	type fetchJob struct {
		row      int
		title    string
		url      string
		circular bool
	}
	var jobs []fetchJob

	for i, it := range g.items {
		label := formatCardLabel(it.title, it.subtitle)
		item := qt.NewQListWidgetItem2(label)
		item.SetTextAlignment2(qt.AlignHCenter | qt.AlignTop)

		tip := it.title
		if it.subtitle != "" {
			tip += " — " + it.subtitle
		}
		item.SetToolTip(tip)

		var placeholder *qt.QPixmap
		if it.circular {
			placeholder = roundAvatar(nil, it.title, cardIconSize, dpr)
		} else {
			placeholder = roundedSquareCover(nil, it.title, cardIconSize, dpr)
		}
		ic := qt.NewQIcon2(placeholder)
		item.SetIcon(ic)
		ic.Delete()

		g.list.AddItemWithItem(item)

		if it.imageURL != "" {
			jobs = append(jobs, fetchJob{
				row:      i,
				title:    it.title,
				url:      it.imageURL,
				circular: it.circular,
			})
		}
	}
	g.list.SetUpdatesEnabled(true)
	g.updateCentering()

	if len(jobs) == 0 || g.w.covers == nil {
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	g.cancel = cancel

	go func() {
		sem := make(chan struct{}, cardFetchWorkers)
		var wg sync.WaitGroup
		for _, job := range jobs {
			if ctx.Err() != nil {
				break
			}
			sem <- struct{}{}
			wg.Add(1)
			go func(j fetchJob) {
				defer wg.Done()
				defer func() { <-sem }()

				reqCtx, reqCancel := context.WithTimeout(ctx, 20*time.Second)
				data, err := g.w.covers.get(reqCtx, j.url)
				reqCancel()
				if err != nil || ctx.Err() != nil {
					return
				}

				mainthread.Start(func() {
					if g.gen != gen || g.w.quitting {
						return
					}
					g.setItemImageBytes(j.row, data)
				})
			}(job)
		}
		wg.Wait()
	}()
}

func (g *cardGrid) setItemImageBytes(row int, data []byte) {
	if row < 0 || row >= g.list.Count() || row >= len(g.items) {
		return
	}
	item := g.list.Item(row)
	if item == nil {
		return
	}
	pix := qt.NewQPixmap()
	defer pix.Delete()
	if !pix.LoadFromDataWithData(data) {
		return
	}
	dpr := g.list.DevicePixelRatioF()
	if dpr <= 0 {
		dpr = 1
	}
	it := g.items[row]
	var rendered *qt.QPixmap
	if it.circular {
		rendered = roundAvatar(pix, it.title, cardIconSize, dpr)
	} else {
		rendered = roundedSquareCover(pix, it.title, cardIconSize, dpr)
	}
	ic := qt.NewQIcon2(rendered)
	item.SetIcon(ic)
	ic.Delete()
}

func formatCardLabel(title, subtitle string) string {
	t := truncateRunes(strings.TrimSpace(title), 22)
	if t == "" {
		t = "…"
	}
	s := truncateRunes(strings.TrimSpace(subtitle), 22)
	if s == "" {
		return t
	}
	return t + "\n" + s
}

func truncateRunes(s string, maxRunes int) string {
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return strings.TrimSpace(string(runes[:maxRunes-1])) + "…"
}

// viewModeToggle is a paired List / Graphical Grid toggle widget placed in
// browse & search headers.
type viewModeToggle struct {
	widget  *qt.QWidget
	listBtn *qt.QToolButton
	gridBtn *qt.QToolButton
}

func newViewModeToggle(w *Window) *viewModeToggle {
	t := &viewModeToggle{widget: qt.NewQWidget2()}

	t.listBtn = qt.NewQToolButton2()
	setThemeIcon(t.listBtn, "view-list-details", "List")
	t.listBtn.SetToolTip("List view")
	t.listBtn.SetCheckable(true)
	t.listBtn.SetAutoRaise(true)
	t.listBtn.OnClicked(func() { w.setBrowseGrid(false, true) })

	t.gridBtn = qt.NewQToolButton2()
	setThemeIcon(t.gridBtn, "view-list-icons", "Grid")
	t.gridBtn.SetToolTip("Graphical grid view")
	t.gridBtn.SetCheckable(true)
	t.gridBtn.SetAutoRaise(true)
	t.gridBtn.OnClicked(func() { w.setBrowseGrid(true, true) })

	layout := qt.NewQHBoxLayout2()
	layout.SetContentsMargins(0, 0, 0, 0)
	layout.SetSpacing(2)
	layout.AddWidget(t.listBtn.QWidget)
	layout.AddWidget(t.gridBtn.QWidget)
	t.widget.SetLayout(layout.QLayout)

	t.sync(w.browseGrid)
	return t
}

func (t *viewModeToggle) sync(grid bool) {
	t.listBtn.SetChecked(!grid)
	t.gridBtn.SetChecked(grid)
}

func (t *viewModeToggle) refreshIcons() {
	setThemeIcon(t.listBtn, "view-list-details", "List")
	setThemeIcon(t.gridBtn, "view-list-icons", "Grid")
}

// dualView pairs a table (List mode) with a cardGrid (Graphical mode) inside a
// QStackedWidget so any tab can switch between List and Grid instantly.
type dualView struct {
	stack *qt.QStackedWidget
	table *qt.QTableWidget
	grid  *cardGrid
}

func newDualView(w *Window, table *qt.QTableWidget) *dualView {
	d := &dualView{
		stack: qt.NewQStackedWidget2(),
		table: table,
		grid:  newCardGrid(w),
	}
	d.stack.AddWidget(table.QWidget)
	d.stack.AddWidget(d.grid.list.QWidget)
	d.setGridMode(w.browseGrid)
	return d
}

func (d *dualView) setGridMode(grid bool) {
	d.grid.setActive(grid)
	if grid {
		d.stack.SetCurrentIndex(1)
	} else {
		d.stack.SetCurrentIndex(0)
	}
}
