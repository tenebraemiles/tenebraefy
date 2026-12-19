package lyrics

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/tenebraemiles/tenebraefy/internal/model"
)

func newTestClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	c := New()
	c.baseURL = srv.URL
	return c
}

func TestFetchExactSynced(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			t.Error("missing User-Agent")
		}
		if r.URL.Path != "/api/get" {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		q := r.URL.Query()
		if q.Get("track_name") != "The Chain" || q.Get("artist_name") != "Fleetwood Mac" || q.Get("duration") != "269" {
			t.Errorf("unexpected query %s", q.Encode())
		}
		_, _ = w.Write([]byte(`{
			"trackName": "The Chain",
			"artistName": "Fleetwood Mac",
			"duration": 269,
			"instrumental": false,
			"syncedLyrics": "[ar:Fleetwood Mac]\n[00:27.93] Listen to the wind blow\n[00:30.885] Watch the sun rise\n[00:35.00]\n"
		}`))
	})

	got, err := c.Fetch(context.Background(), model.Track{
		Name:       "The Chain",
		Artists:    []string{"Fleetwood Mac"},
		Album:      "Rumours",
		DurationMs: 269100,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !got.Synced || got.Provider != "LRCLIB" {
		t.Fatalf("unexpected metadata: %+v", got)
	}
	if len(got.Lines) != 3 {
		t.Fatalf("got %d lines, want 3: %+v", len(got.Lines), got.Lines)
	}
	if got.Lines[0].StartMs != 27930 || got.Lines[0].Text != "Listen to the wind blow" {
		t.Errorf("line 0 = %+v", got.Lines[0])
	}
	if got.Lines[1].StartMs != 30885 || got.Lines[1].Text != "Watch the sun rise" {
		t.Errorf("line 1 = %+v", got.Lines[1])
	}
	if got.Lines[2].StartMs != 35000 || got.Lines[2].Text != "" {
		t.Errorf("line 2 = %+v", got.Lines[2])
	}
}

func TestFetchFallsBackToSearchAndCleanedTitle(t *testing.T) {
	var queries []string
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.Path+"?"+r.URL.Query().Get("track_name"))
		if r.URL.Path == "/api/get" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.URL.Query().Get("track_name") != "Bohemian Rhapsody" {
			_, _ = w.Write([]byte(`[]`))
			return
		}
		_, _ = w.Write([]byte(`[
			{"trackName": "Bohemian Rhapsody", "artistName": "Queen", "duration": 354, "plainLyrics": "Plain only"},
			{"trackName": "Bohemian Rhapsody", "artistName": "Queen", "duration": 355, "syncedLyrics": "[00:01.00] Is this the real life?"},
			{"trackName": "Bohemian Rhapsody", "artistName": "Queen", "duration": 180, "syncedLyrics": "[00:01.00] Wrong edit"}
		]`))
	})

	got, err := c.Fetch(context.Background(), model.Track{
		Name:       "Bohemian Rhapsody - Remastered 2011",
		Artists:    []string{"Queen"},
		Album:      "A Night At The Opera (Deluxe Remastered Version)",
		DurationMs: 354320,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !got.Synced || len(got.Lines) != 1 || got.Lines[0].Text != "Is this the real life?" {
		t.Fatalf("unexpected lyrics: %+v", got)
	}
	if len(queries) != 3 {
		t.Errorf("queries = %v, want 3 attempts (get, raw search, cleaned search)", queries)
	}
}

func TestFetchPlainAndInstrumental(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("track_name") {
		case "Plain":
			_, _ = w.Write([]byte(`{"plainLyrics": "Line one\nLine two"}`))
		case "Instrumental":
			_, _ = w.Write([]byte(`{"instrumental": true, "plainLyrics": null, "syncedLyrics": null}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	plain, err := c.Fetch(context.Background(), model.Track{Name: "Plain", Artists: []string{"A"}})
	if err != nil {
		t.Fatal(err)
	}
	if plain.Synced || len(plain.Lines) != 2 || plain.Lines[0].Text != "Line one" {
		t.Errorf("plain = %+v", plain)
	}

	_, err = c.Fetch(context.Background(), model.Track{Name: "Instrumental", Artists: []string{"A"}})
	if err != ErrNotFound {
		t.Errorf("instrumental err = %v, want ErrNotFound", err)
	}
}

func TestParseLRCMultiTimestampAndOffset(t *testing.T) {
	raw := "[offset:500]\n[00:10.00][01:05.2] Chorus\n[00:05.50] Verse\n"
	lines := parseLRC(raw)
	if len(lines) != 3 {
		t.Fatalf("got %d lines: %+v", len(lines), lines)
	}
	if lines[0].StartMs != 6000 || lines[0].Text != "Verse" {
		t.Errorf("line 0 = %+v", lines[0])
	}
	if lines[1].StartMs != 10500 || lines[1].Text != "Chorus" {
		t.Errorf("line 1 = %+v", lines[1])
	}
	if lines[2].StartMs != 65700 || lines[2].Text != "Chorus" {
		t.Errorf("line 2 = %+v", lines[2])
	}
}
