package webapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

const searchResponse = `{"tracks": {"items": [
	{
		"uri": "spotify:track:1",
		"name": "Song",
		"duration_ms": 185000,
		"artists": [{"name": "A"}, {"name": "B"}],
		"album": {"name": "Album", "images": [
			{"url": "large", "width": 640},
			{"url": "medium", "width": 300},
			{"url": "small", "width": 64}
		]}
	},
	null
]}}`

func TestSearchTracks(t *testing.T) {
	var tokens, requests int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		// The first token is rejected, as if it had expired.
		if r.Header.Get("Authorization") != "Bearer token-2" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/search" || r.URL.Query().Get("q") != "query" || r.URL.Query().Get("type") != "track" {
			t.Errorf("unexpected request %s", r.URL)
		}
		_, _ = w.Write([]byte(searchResponse))
	}))
	defer srv.Close()

	c := New(func(context.Context) (string, error) {
		tokens++
		return "token-" + string(rune('0'+tokens)), nil
	})
	c.baseURL = srv.URL

	tracks, err := c.SearchTracks(context.Background(), "query")
	if err != nil {
		t.Fatal(err)
	}
	if tokens != 2 || requests != 2 {
		t.Errorf("got %d tokens and %d requests, want 2 and 2", tokens, requests)
	}
	if len(tracks) != 1 {
		t.Fatalf("got %d tracks, want 1", len(tracks))
	}

	track := tracks[0]
	if track.URI != "spotify:track:1" || track.Name != "Song" || track.Album != "Album" || track.DurationMs != 185000 {
		t.Errorf("unexpected track %+v", track)
	}
	if got := track.ArtistNames(); got != "A, B" {
		t.Errorf("artists = %q, want %q", got, "A, B")
	}
	if track.CoverURL != "medium" {
		t.Errorf("cover = %q, want the smallest image at least 128px wide", track.CoverURL)
	}
}

func TestSearchTracksRateLimited(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "7")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()

	c := New(func(context.Context) (string, error) { return "token", nil })
	c.baseURL = srv.URL

	_, err := c.SearchTracks(context.Background(), "query")
	if err == nil || err.Error() != "rate limited by Spotify, retry in 7s" {
		t.Errorf("err = %v, want a rate limit error", err)
	}
}

func TestMe(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/me" {
			t.Errorf("unexpected request %s", r.URL)
		}
		_, _ = w.Write([]byte(`{"id": "user1", "display_name": "Some User", "images": [
			{"url": "small", "width": 64}, {"url": "large", "width": 300}
		]}`))
	}))
	defer srv.Close()

	c := New(func(context.Context) (string, error) { return "token", nil })
	c.baseURL = srv.URL

	me, err := c.Me(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if me.ID != "user1" || me.DisplayName != "Some User" || me.ImageURL != "large" {
		t.Errorf("unexpected profile %+v", me)
	}
}
