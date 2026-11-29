// Package webapi is a minimal client for the parts of the Spotify Web API
// that the playback engine does not cover.
package webapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/tenebraemiles/tenebraefy/internal/model"
)

const (
	defaultBaseURL = "https://api.spotify.com/v1"
	searchLimit    = 50
	// tokenTTL is shorter than the hour Spotify tokens last, so a cached
	// token is never used right as it expires.
	tokenTTL = 45 * time.Minute
)

// TokenFunc returns a fresh Web API access token.
type TokenFunc func(ctx context.Context) (string, error)

type Client struct {
	http     *http.Client
	baseURL  string
	getToken TokenFunc

	mu        sync.Mutex
	token     string
	tokenTime time.Time
}

func New(getToken TokenFunc) *Client {
	return &Client{
		http:     &http.Client{Timeout: 15 * time.Second},
		baseURL:  defaultBaseURL,
		getToken: getToken,
	}
}

func (c *Client) cachedToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.token != "" && time.Since(c.tokenTime) < tokenTTL {
		return c.token, nil
	}

	token, err := c.getToken(ctx)
	if err != nil {
		return "", fmt.Errorf("getting access token: %w", err)
	}
	c.token, c.tokenTime = token, time.Now()
	return token, nil
}

func (c *Client) dropToken() {
	c.mu.Lock()
	c.token = ""
	c.mu.Unlock()
}

// get decodes the JSON response of a GET request into out, retrying once with
// a new token if the cached one was rejected.
func (c *Client) get(ctx context.Context, path string, query url.Values, out any) error {
	for attempt := 0; ; attempt++ {
		token, err := c.cachedToken(ctx)
		if err != nil {
			return err
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path+"?"+query.Encode(), nil)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+token)

		resp, err := c.http.Do(req)
		if err != nil {
			return err
		}

		switch {
		case resp.StatusCode == http.StatusUnauthorized && attempt == 0:
			resp.Body.Close()
			c.dropToken()
			continue
		case resp.StatusCode == http.StatusTooManyRequests:
			resp.Body.Close()
			return fmt.Errorf("rate limited by Spotify, retry in %ss", resp.Header.Get("Retry-After"))
		case resp.StatusCode != http.StatusOK:
			resp.Body.Close()
			return fmt.Errorf("spotify web api: %s", resp.Status)
		}

		err = json.NewDecoder(resp.Body).Decode(out)
		resp.Body.Close()
		return err
	}
}

type apiTrack struct {
	URI        string `json:"uri"`
	Name       string `json:"name"`
	DurationMs int    `json:"duration_ms"`
	Artists    []struct {
		Name string `json:"name"`
	} `json:"artists"`
	Album struct {
		Name   string `json:"name"`
		Images []struct {
			URL   string `json:"url"`
			Width int    `json:"width"`
		} `json:"images"`
	} `json:"album"`
}

func (t apiTrack) toModel() model.Track {
	track := model.Track{
		URI:        t.URI,
		Name:       t.Name,
		Album:      t.Album.Name,
		DurationMs: t.DurationMs,
	}
	for _, a := range t.Artists {
		track.Artists = append(track.Artists, a.Name)
	}
	// Spotify lists images largest first; prefer the smallest that still
	// looks sharp in the now-playing bar.
	for _, img := range t.Album.Images {
		if track.CoverURL == "" || img.Width >= 128 {
			track.CoverURL = img.URL
		}
	}
	return track
}

// SearchTracks returns the tracks matching query.
func (c *Client) SearchTracks(ctx context.Context, query string) ([]model.Track, error) {
	var resp struct {
		Tracks struct {
			Items []apiTrack `json:"items"`
		} `json:"tracks"`
	}

	params := url.Values{
		"q":     {query},
		"type":  {"track"},
		"limit": {fmt.Sprint(searchLimit)},
	}
	if err := c.get(ctx, "/search", params, &resp); err != nil {
		return nil, err
	}

	tracks := make([]model.Track, 0, len(resp.Tracks.Items))
	for _, t := range resp.Tracks.Items {
		// Spotify occasionally returns null entries.
		if t.URI == "" {
			continue
		}
		tracks = append(tracks, t.toModel())
	}
	return tracks, nil
}

// Profile is the user's Spotify profile.
type Profile struct {
	ID          string
	DisplayName string
	// ImageURL is the profile picture, empty when the user has none.
	ImageURL string
}

// Me returns the profile of the logged-in user.
func (c *Client) Me(ctx context.Context) (*Profile, error) {
	var resp struct {
		ID          string `json:"id"`
		DisplayName string `json:"display_name"`
		Images      []struct {
			URL   string `json:"url"`
			Width int    `json:"width"`
		} `json:"images"`
	}
	if err := c.get(ctx, "/me", url.Values{}, &resp); err != nil {
		return nil, err
	}

	profile := &Profile{ID: resp.ID, DisplayName: resp.DisplayName}
	// Pick the largest picture; it is shown small, but sharp on HiDPI.
	best := -1
	for _, img := range resp.Images {
		if img.Width > best {
			profile.ImageURL, best = img.URL, img.Width
		}
	}
	return profile, nil
}
