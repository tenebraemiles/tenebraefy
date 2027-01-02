package ui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tenebraemiles/tenebraefy/internal/model"
)

func TestCoverCacheDeduplicatesConcurrentFetches(t *testing.T) {
	var hits atomic.Int32
	gate := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		<-gate
		_, _ = w.Write([]byte("image-bytes"))
	}))
	defer srv.Close()

	cache := newCoverCache()
	const callers = 6
	var wg sync.WaitGroup
	wg.Add(callers)
	errs := make(chan error, callers)
	for range callers {
		go func() {
			defer wg.Done()
			data, err := cache.get(context.Background(), srv.URL+"/cover.jpg")
			if err != nil {
				errs <- err
				return
			}
			if string(data) != "image-bytes" {
				t.Errorf("got %q, want image-bytes", data)
			}
		}()
	}

	// Wait until the single HTTP request reaches the server, then release it.
	deadline := time.Now().Add(2 * time.Second)
	for hits.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	close(gate)
	wg.Wait()
	close(errs)

	for err := range errs {
		t.Fatal(err)
	}
	if got := hits.Load(); got != 1 {
		t.Errorf("server hit %d times, want 1", got)
	}

	// Subsequent hit is served from cache without hitting the server.
	if _, err := cache.get(context.Background(), srv.URL+"/cover.jpg"); err != nil {
		t.Fatal(err)
	}
	if got := hits.Load(); got != 1 {
		t.Errorf("cached request hit server (%d hits)", got)
	}
}

func TestCoverCacheRejectsOversizedImage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(make([]byte, maxCoverBytes+10))
	}))
	defer srv.Close()

	cache := newCoverCache()
	if _, err := cache.get(context.Background(), srv.URL+"/huge.jpg"); err == nil {
		t.Fatal("expected error for oversized cover image")
	}
	if cache.len() != 0 {
		t.Errorf("oversized image was cached")
	}
}

func TestCoverCacheEvictsByByteBudget(t *testing.T) {
	cache := newCoverCacheWithLimits(64, 100)
	cache.put("a", make([]byte, 40))
	cache.put("b", make([]byte, 40))
	// Access "a" so "b" becomes least recently used.
	if _, ok := cache.lookup("a"); !ok {
		t.Fatal("expected a in cache")
	}
	cache.put("c", make([]byte, 40))

	if cache.bytesUsed() > 100 {
		t.Fatalf("bytesUsed = %d, exceeds 100", cache.bytesUsed())
	}
	if _, ok := cache.lookup("b"); ok {
		t.Error("expected oldest entry b to be evicted")
	}
	if _, ok := cache.lookup("a"); !ok {
		t.Error("expected recently used entry a to remain")
	}
	if _, ok := cache.lookup("c"); !ok {
		t.Error("expected new entry c to remain")
	}
}

func TestTrackHeadingAndFormatDuration(t *testing.T) {
	if got := trackHeading(model.Track{Name: "Song"}); got != "Song" {
		t.Errorf("trackHeading without artists = %q, want Song", got)
	}
	if got := trackHeading(model.Track{Name: "Song", Artists: []string{"A", "B"}}); got != "Song · A, B" {
		t.Errorf("trackHeading = %q", got)
	}
	if got := formatDuration(-5000); got != "0:00" {
		t.Errorf("formatDuration(-5000) = %q, want 0:00", got)
	}
	if got := formatDuration(3661000); got != "1:01:01" {
		t.Errorf("formatDuration(3661000) = %q, want 1:01:01", got)
	}
}

func TestSamePlayQueue(t *testing.T) {
	cur := model.Track{URI: "u1", Name: "One", Artists: []string{"A"}, DurationMs: 1000}
	q1 := &model.PlayQueue{Current: &cur, Next: []model.Track{{URI: "u2", Name: "Two", Artists: []string{"B"}}}}
	cur2 := cur
	q2 := &model.PlayQueue{Current: &cur2, Next: []model.Track{{URI: "u2", Name: "Two", Artists: []string{"B"}}}}
	if !samePlayQueue(q1, q2) {
		t.Error("identical queues compared unequal")
	}
	q2.Next[0].Name = "Changed"
	if samePlayQueue(q1, q2) {
		t.Error("different queues compared equal")
	}
}

func TestModelURIHelpersAndFormatCount(t *testing.T) {
	if got := model.SpotifyID("spotify:track:abc123"); got != "abc123" {
		t.Errorf("SpotifyID = %q, want abc123", got)
	}
	if got := model.SpotifyWebURL("spotify:album:xyz"); got != "https://open.spotify.com/album/xyz" {
		t.Errorf("SpotifyWebURL = %q", got)
	}
	if got := formatCount(1_250_000); got != "1.2M" && got != "1.3M" {
		t.Errorf("formatCount(1250000) = %q", got)
	}
	if got := formatCount(4500); got != "4.5K" {
		t.Errorf("formatCount(4500) = %q", got)
	}
	if got := formatCardLabel("Eclipse Over Oslo", "Nocturne Pulse"); got != "Eclipse Over Oslo\nNocturne Pulse" {
		t.Errorf("formatCardLabel = %q", got)
	}
	if items := artistsToGridItems([]model.Artist{{Name: "Band", Followers: 12000, ImageURL: "https://example/img"}}); len(items) != 1 || !items[0].circular || items[0].subtitle != "12.0K followers" {
		t.Errorf("artistsToGridItems = %+v", items)
	}
}

func TestGridLeftPadding(t *testing.T) {
	cases := []struct {
		listW int
		sb    int
		sbVis bool
		count int
		want  int
	}{
		{listW: 0, sb: 14, sbVis: false, count: 6, want: 0},
		{listW: 672, sb: 14, sbVis: false, count: 0, want: 0},
		{listW: 160, sb: 14, sbVis: false, count: 6, want: 0},
		// 672 - 14 - 4 = 654 -> 3 cols (498px); visibleW=672 -> (672-498)/2 = 87.
		{listW: 672, sb: 14, sbVis: false, count: 6, want: 87},
		// Same width with scrollbar visible -> visibleW=658 -> (658-498)/2 = 80.
		{listW: 672, sb: 14, sbVis: true, count: 6, want: 80},
		// Right at 4-col boundary: 682 - 14 - 4 = 664 -> 4 cols, maxSafePad=0 (doesn't wrap to 3).
		{listW: 682, sb: 14, sbVis: false, count: 6, want: 0},
		// Wide window with only 4 items -> centers all 4 items.
		{listW: 1200, sb: 14, sbVis: false, count: 4, want: (1200 - 4*cardGridWidth) / 2},
		// Wide window with 20 items -> 7 cols (1162px) inside 1182px layoutW.
		{listW: 1200, sb: 14, sbVis: false, count: 20, want: (1200 - 7*cardGridWidth) / 2},
	}
	for _, tc := range cases {
		if got := gridLeftPadding(tc.listW, tc.sb, tc.sbVis, tc.count); got != tc.want {
			t.Errorf("gridLeftPadding(%d, %d, %v, %d) = %d, want %d", tc.listW, tc.sb, tc.sbVis, tc.count, got, tc.want)
		}
	}
}

func TestSecurityURLValidatorsAndLyricsCache(t *testing.T) {
	cache := newCoverCache()
	for _, bad := range []string{"", "file:///etc/passwd", "javascript:alert(1)", "ftp://example.com/a.jpg", "https://"} {
		if _, err := cache.get(context.Background(), bad); err == nil {
			t.Errorf("coverCache.get(%q) succeeded, want error", bad)
		}
	}

	if !isSafeHTTPSURL("https://accounts.spotify.com/activate") {
		t.Error("expected valid https URL to pass isSafeHTTPSURL")
	}
	for _, bad := range []string{"http://example.com", "file:///C:/Windows/win.ini", "javascript:alert(1)", "ms-msdt:/id", ""} {
		if isSafeHTTPSURL(bad) {
			t.Errorf("isSafeHTTPSURL(%q) = true, want false", bad)
		}
	}

	lc := newLyricsCache(2)
	ly1 := &model.Lyrics{Provider: "A"}
	ly2 := &model.Lyrics{Provider: "B"}
	ly3 := &model.Lyrics{Provider: "C"}
	lc.Add("u1", ly1)
	lc.Add("u2", ly2)
	if got, ok := lc.Get("u1"); !ok || got != ly1 {
		t.Fatalf("expected u1 hit")
	}
	lc.Add("u3", ly3) // evicts u2
	if _, ok := lc.Get("u2"); ok {
		t.Error("expected u2 to be evicted")
	}
	if got, ok := lc.Get("u3"); !ok || got != ly3 {
		t.Error("expected u3 hit")
	}
}

func TestQueueFastHelpers(t *testing.T) {
	if d0, d4 := queuePollDelay(0), queuePollDelay(4); d0 >= d4 {
		t.Errorf("expected progressive poll delay, got attempt0=%v attempt4=%v", d0, d4)
	}

	a := []model.Track{{URI: "spotify:track:1", Name: ""}, {URI: "spotify:track:2", Name: ""}}
	b := []model.Track{{URI: "spotify:track:1", Name: "Song 1"}, {URI: "spotify:track:2", Name: "Song 2"}}
	if !sameTrackURIs(a, b) {
		t.Error("sameTrackURIs returned false for matching URIs")
	}

	q := &queuePanel{w: &Window{rawTracks: b}}
	pq := &model.PlayQueue{
		Current: &model.Track{URI: "spotify:track:1"},
		Next:    []model.Track{{URI: "spotify:track:2"}},
	}
	q.hydrateFromLocal(pq)
	if pq.Current.Name != "Song 1" || pq.Next[0].Name != "Song 2" {
		t.Errorf("hydrateFromLocal did not fill metadata: current=%+v next=%+v", pq.Current, pq.Next)
	}
}

func TestPruneCoverDiskCache(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	for i, name := range []string{"old.img", "mid.img", "new.img"} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, make([]byte, 50), 0o600); err != nil {
			t.Fatal(err)
		}
		ts := now.Add(time.Duration(i-3) * time.Minute)
		if err := os.Chtimes(p, ts, ts); err != nil {
			t.Fatal(err)
		}
	}

	pruneCoverDiskCache(dir, 2, 120)

	if _, err := os.Stat(filepath.Join(dir, "old.img")); !os.IsNotExist(err) {
		t.Error("expected oldest file old.img to be pruned")
	}
	if _, err := os.Stat(filepath.Join(dir, "new.img")); err != nil {
		t.Errorf("expected newest file new.img to remain: %v", err)
	}
}
