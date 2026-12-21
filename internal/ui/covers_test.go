package ui

import (
	"context"
	"net/http"
	"net/http/httptest"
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
}
