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
		if r.URL.Path != "/me" || r.URL.RawQuery != "" || r.RequestURI != "/me" {
			t.Errorf("unexpected request %s (uri %q)", r.URL, r.RequestURI)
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

func TestDropTokenOnlyClearsMatchingToken(t *testing.T) {
	c := New(func(context.Context) (string, error) { return "fresh", nil })
	c.token = "fresh"
	c.dropToken("stale")
	if c.token != "fresh" {
		t.Errorf("dropToken cleared a newer token: got %q", c.token)
	}
	c.dropToken("fresh")
	if c.token != "" {
		t.Errorf("dropToken did not clear matching token: got %q", c.token)
	}
}

func TestSearchMultiType(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search" || r.URL.Query().Get("type") != "track,album,artist,playlist" {
			t.Fatalf("unexpected request %s", r.URL)
		}
		_, _ = w.Write([]byte(`{
			"tracks": {"items": [{"uri": "spotify:track:t1", "name": "T1", "duration_ms": 120000, "artists": [{"uri": "spotify:artist:ar1", "name": "Ar1"}], "album": {"uri": "spotify:album:al1", "name": "Al1"}}]},
			"albums": {"items": [{"uri": "spotify:album:al1", "name": "Al1", "release_date": "2020-01-01", "total_tracks": 10, "artists": [{"uri": "spotify:artist:ar1", "name": "Ar1"}]}]},
			"artists": {"items": [{"uri": "spotify:artist:ar1", "name": "Ar1", "followers": {"total": 42000}, "genres": ["rock"]}]},
			"playlists": {"items": [null, {"uri": "spotify:playlist:pl1", "name": "Pl1", "owner": {"id": "u1", "display_name": "Owner"}, "tracks": {"total": 12}}]}
		}`))
	}))
	defer srv.Close()

	c := New(func(context.Context) (string, error) { return "tok", nil })
	c.baseURL = srv.URL

	res, err := c.Search(context.Background(), "rock")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Tracks) != 1 || res.Tracks[0].AlbumURI != "spotify:album:al1" || res.Tracks[0].ArtistURIs[0] != "spotify:artist:ar1" {
		t.Errorf("unexpected tracks: %+v", res.Tracks)
	}
	if len(res.Albums) != 1 || res.Albums[0].TotalTracks != 10 {
		t.Errorf("unexpected albums: %+v", res.Albums)
	}
	if len(res.Artists) != 1 || res.Artists[0].Followers != 42000 {
		t.Errorf("unexpected artists: %+v", res.Artists)
	}
	if len(res.Playlists) != 1 || res.Playlists[0].Owner != "Owner" {
		t.Errorf("unexpected playlists: %+v", res.Playlists)
	}
}

func TestAlbumArtistDevicesAndPlaylists(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/albums/al1":
			_, _ = w.Write([]byte(`{
				"uri": "spotify:album:al1", "name": "Rumours", "album_type": "album", "release_date": "1977",
				"artists": [{"uri": "spotify:artist:ar1", "name": "Fleetwood Mac"}],
				"images": [{"url": "cov", "width": 640}],
				"tracks": {"items": [{"uri": "spotify:track:t1", "name": "The Chain", "duration_ms": 269000, "artists": [{"uri": "spotify:artist:ar1", "name": "Fleetwood Mac"}]}]}
			}`))
		case r.Method == http.MethodGet && r.URL.Path == "/artists/ar1":
			_, _ = w.Write([]byte(`{"uri": "spotify:artist:ar1", "name": "Fleetwood Mac", "followers": {"total": 1000000}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/artists/ar1/top-tracks":
			_, _ = w.Write([]byte(`{"tracks": [{"uri": "spotify:track:t1", "name": "The Chain"}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/artists/ar1/albums":
			_, _ = w.Write([]byte(`{"items": [{"uri": "spotify:album:al1", "name": "Rumours"}, {"uri": "spotify:album:al1", "name": "Rumours"}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/me/player/devices":
			_, _ = w.Write([]byte(`{"devices": [{"id": "d1", "name": "tenebraefy", "type": "Computer", "is_active": true, "volume_percent": 80}]}`))
		case r.Method == http.MethodPut && r.URL.Path == "/me/player":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/users/u1/playlists":
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"uri": "spotify:playlist:new1", "name": "Road Trip"}`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := New(func(context.Context) (string, error) { return "tok", nil })
	c.baseURL = srv.URL

	al, err := c.Album(context.Background(), "al1")
	if err != nil || al.Name != "Rumours" || len(al.Tracks) != 1 || al.Tracks[0].AlbumURI != "spotify:album:al1" {
		t.Fatalf("Album = %+v, err = %v", al, err)
	}
	ar, err := c.Artist(context.Background(), "ar1")
	if err != nil || ar.Name != "Fleetwood Mac" || len(ar.TopTracks) != 1 || len(ar.Albums) != 1 {
		t.Fatalf("Artist = %+v, err = %v", ar, err)
	}
	devs, err := c.Devices(context.Background())
	if err != nil || len(devs) != 1 || !devs[0].IsActive {
		t.Fatalf("Devices = %+v, err = %v", devs, err)
	}
	if err := c.TransferPlayback(context.Background(), "d1", true); err != nil {
		t.Fatal(err)
	}
	pl, err := c.CreatePlaylist(context.Background(), "u1", "Road Trip", "", false)
	if err != nil || pl.URI != "spotify:playlist:new1" {
		t.Fatalf("CreatePlaylist = %+v, err = %v", pl, err)
	}
}
