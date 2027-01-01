// Package webapi is a client for the parts of the Spotify Web API that the
// playback engine does not cover (search, browsing albums/artists, home feed,
// Spotify Connect devices, and playlist management).
package webapi

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"
	"golang.org/x/sync/singleflight"

	"github.com/tenebraemiles/tenebraefy/internal/model"
)

const (
	defaultBaseURL  = "https://api.spotify.com/v1"
	searchLimit     = 50
	browseLimit     = 20
	maxResponseSize = 4 << 20
	// tokenTTL is shorter than the hour Spotify tokens last, so a cached
	// token is never used right as it expires.
	tokenTTL = 45 * time.Minute
)

// RateLimitError reports an HTTP 429 from the Spotify Web API along with the
// server's advised Retry-After duration (when provided).
type RateLimitError struct {
	RetryAfter time.Duration
	raw        string
}

func (e *RateLimitError) Error() string {
	if e.raw != "" {
		return fmt.Sprintf("rate limited by Spotify, retry in %ss", e.raw)
	}
	return "rate limited by Spotify"
}

// TokenFunc returns a fresh Web API access token.
type TokenFunc func(ctx context.Context) (string, error)

type Client struct {
	http     *http.Client
	baseURL  string
	getToken TokenFunc

	mu         sync.Mutex
	token      string
	tokenTime  time.Time
	tokenGroup singleflight.Group
}

func New(getToken TokenFunc) *Client {
	return &Client{
		http: &http.Client{
			Timeout: 15 * time.Second,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 3 {
					return errors.New("stopped after 3 redirects")
				}
				// Never leak the Spotify Bearer token across hosts or schemes.
				if len(via) > 0 && (!strings.EqualFold(req.URL.Host, via[0].URL.Host) || req.URL.Scheme != via[0].URL.Scheme) {
					return errors.New("refusing cross-origin redirect")
				}
				return nil
			},
			Transport: &http.Transport{
				MaxIdleConns:        12,
				MaxIdleConnsPerHost: 6,
				IdleConnTimeout:     30 * time.Second,
				TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
			},
		},
		baseURL:  defaultBaseURL,
		getToken: getToken,
	}
}

func (c *Client) cachedToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	if c.token != "" && time.Since(c.tokenTime) < tokenTTL {
		tok := c.token
		c.mu.Unlock()
		return tok, nil
	}
	c.mu.Unlock()

	// Deduplicate concurrent refreshes without holding c.mu across I/O.
	ch := c.tokenGroup.DoChan("token", func() (any, error) {
		c.mu.Lock()
		if c.token != "" && time.Since(c.tokenTime) < tokenTTL {
			tok := c.token
			c.mu.Unlock()
			return tok, nil
		}
		c.mu.Unlock()

		fetchCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		token, err := c.getToken(fetchCtx)
		if err != nil {
			return "", fmt.Errorf("getting access token: %w", err)
		}
		c.mu.Lock()
		c.token, c.tokenTime = token, time.Now()
		c.mu.Unlock()
		return token, nil
	})

	select {
	case res := <-ch:
		if res.Err != nil {
			return "", res.Err
		}
		return res.Val.(string), nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func (c *Client) dropToken(bad string) {
	c.mu.Lock()
	if c.token == bad {
		c.token = ""
	}
	c.mu.Unlock()
}

func (c *Client) get(ctx context.Context, path string, query url.Values, out any) error {
	return c.doJSON(ctx, http.MethodGet, path, query, nil, out)
}

// doJSON sends an authenticated Web API request, retrying once with a fresh
// token on 401 Unauthorized.
func (c *Client) doJSON(ctx context.Context, method, path string, query url.Values, body any, out any) error {
	reqURL := c.baseURL + path
	if len(query) > 0 {
		reqURL += "?" + query.Encode()
	}

	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return err
		}
	}

	for attempt := 0; ; attempt++ {
		token, err := c.cachedToken(ctx)
		if err != nil {
			return err
		}

		var bodyReader io.Reader
		if payload != nil {
			bodyReader = bytes.NewReader(payload)
		}
		req, err := http.NewRequestWithContext(ctx, method, reqURL, bodyReader)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}

		resp, err := c.http.Do(req)
		if err != nil {
			return err
		}

		drainAndClose := func() {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
		}

		switch {
		case resp.StatusCode == http.StatusUnauthorized && attempt == 0:
			drainAndClose()
			c.dropToken(token)
			continue
		case resp.StatusCode == http.StatusTooManyRequests:
			retryAfter := resp.Header.Get("Retry-After")
			drainAndClose()
			var wait time.Duration
			if secs, parseErr := strconv.Atoi(retryAfter); parseErr == nil && secs > 0 {
				wait = time.Duration(secs) * time.Second
			}
			return &RateLimitError{RetryAfter: wait, raw: retryAfter}
		case resp.StatusCode < 200 || resp.StatusCode >= 300:
			status := resp.Status
			drainAndClose()
			return fmt.Errorf("spotify web api: %s", status)
		}

		if out != nil && resp.StatusCode != http.StatusNoContent {
			err = json.NewDecoder(io.LimitReader(resp.Body, maxResponseSize)).Decode(out)
		}
		drainAndClose()
		return err
	}
}

type apiImage struct {
	URL   string `json:"url"`
	Width int    `json:"width"`
}

func bestCover(images []apiImage) string {
	// Spotify lists images largest first; prefer the smallest that still
	// looks sharp in the now-playing bar and thumbnails.
	var cover string
	for _, img := range images {
		if cover == "" || img.Width >= 128 {
			cover = img.URL
		}
	}
	return cover
}

func largestImage(images []apiImage) string {
	var bestURL string
	bestW := -1
	for _, img := range images {
		if img.Width > bestW {
			bestURL, bestW = img.URL, img.Width
		}
	}
	return bestURL
}

type apiArtistRef struct {
	URI  string `json:"uri"`
	Name string `json:"name"`
}

type apiAlbumRef struct {
	URI         string         `json:"uri"`
	Name        string         `json:"name"`
	AlbumType   string         `json:"album_type"`
	ReleaseDate string         `json:"release_date"`
	TotalTracks int            `json:"total_tracks"`
	Artists     []apiArtistRef `json:"artists"`
	Images      []apiImage     `json:"images"`
}

func (a apiAlbumRef) toModel() model.Album {
	album := model.Album{
		URI:         a.URI,
		Name:        a.Name,
		AlbumType:   a.AlbumType,
		ReleaseDate: a.ReleaseDate,
		TotalTracks: a.TotalTracks,
		Artists:     make([]string, len(a.Artists)),
		ArtistURIs:  make([]string, len(a.Artists)),
		CoverURL:    largestImage(a.Images),
	}
	for i, ar := range a.Artists {
		album.Artists[i] = ar.Name
		album.ArtistURIs[i] = ar.URI
	}
	return album
}

type apiTrack struct {
	URI         string         `json:"uri"`
	Name        string         `json:"name"`
	DurationMs  int            `json:"duration_ms"`
	TrackNumber int            `json:"track_number"`
	Explicit    bool           `json:"explicit"`
	Artists     []apiArtistRef `json:"artists"`
	Album       apiAlbumRef    `json:"album"`
}

func (t apiTrack) toModel() model.Track {
	track := model.Track{
		URI:         t.URI,
		Name:        t.Name,
		Album:       t.Album.Name,
		AlbumURI:    t.Album.URI,
		DurationMs:  t.DurationMs,
		TrackNumber: t.TrackNumber,
		Explicit:    t.Explicit,
		Artists:     make([]string, len(t.Artists)),
		ArtistURIs:  make([]string, len(t.Artists)),
		CoverURL:    bestCover(t.Album.Images),
	}
	for i, a := range t.Artists {
		track.Artists[i] = a.Name
		track.ArtistURIs[i] = a.URI
	}
	return track
}

type apiArtist struct {
	URI       string     `json:"uri"`
	Name      string     `json:"name"`
	Genres    []string   `json:"genres"`
	Images    []apiImage `json:"images"`
	Followers struct {
		Total int `json:"total"`
	} `json:"followers"`
}

func (a apiArtist) toModel() model.Artist {
	return model.Artist{
		URI:       a.URI,
		Name:      a.Name,
		Followers: a.Followers.Total,
		Genres:    a.Genres,
		ImageURL:  largestImage(a.Images),
	}
}

type apiPlaylist struct {
	URI         string     `json:"uri"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	Images      []apiImage `json:"images"`
	Owner       struct {
		ID          string `json:"id"`
		DisplayName string `json:"display_name"`
	} `json:"owner"`
	Tracks struct {
		Total int `json:"total"`
	} `json:"tracks"`
}

func (p apiPlaylist) toModel() model.Playlist {
	owner := p.Owner.DisplayName
	if owner == "" {
		owner = p.Owner.ID
	}
	return model.Playlist{
		URI:         p.URI,
		Name:        p.Name,
		Description: p.Description,
		Owner:       owner,
		OwnerID:     p.Owner.ID,
		Length:      p.Tracks.Total,
		CoverURL:    bestCover(p.Images),
	}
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
		"limit": {strconv.Itoa(searchLimit)},
	}
	if err := c.get(ctx, "/search", params, &resp); err != nil {
		return nil, err
	}

	tracks := make([]model.Track, 0, len(resp.Tracks.Items))
	for _, t := range resp.Tracks.Items {
		if t.URI == "" {
			continue
		}
		tracks = append(tracks, t.toModel())
	}
	return tracks, nil
}

// Search queries tracks, albums, artists, and playlists matching query.
func (c *Client) Search(ctx context.Context, query string) (*model.SearchResults, error) {
	var resp struct {
		Tracks struct {
			Items []apiTrack `json:"items"`
		} `json:"tracks"`
		Albums struct {
			Items []apiAlbumRef `json:"items"`
		} `json:"albums"`
		Artists struct {
			Items []apiArtist `json:"items"`
		} `json:"artists"`
		Playlists struct {
			Items []*apiPlaylist `json:"items"`
		} `json:"playlists"`
	}

	params := url.Values{
		"q":     {query},
		"type":  {"track,album,artist,playlist"},
		"limit": {strconv.Itoa(browseLimit)},
	}
	if err := c.get(ctx, "/search", params, &resp); err != nil {
		return nil, err
	}

	out := &model.SearchResults{
		Tracks:    make([]model.Track, 0, len(resp.Tracks.Items)),
		Albums:    make([]model.Album, 0, len(resp.Albums.Items)),
		Artists:   make([]model.Artist, 0, len(resp.Artists.Items)),
		Playlists: make([]model.Playlist, 0, len(resp.Playlists.Items)),
	}
	for _, t := range resp.Tracks.Items {
		if t.URI != "" {
			out.Tracks = append(out.Tracks, t.toModel())
		}
	}
	for _, a := range resp.Albums.Items {
		if a.URI != "" {
			out.Albums = append(out.Albums, a.toModel())
		}
	}
	for _, a := range resp.Artists.Items {
		if a.URI != "" {
			out.Artists = append(out.Artists, a.toModel())
		}
	}
	for _, p := range resp.Playlists.Items {
		if p != nil && p.URI != "" {
			out.Playlists = append(out.Playlists, p.toModel())
		}
	}
	return out, nil
}

// Track fetches metadata for a single track ID.
func (c *Client) Track(ctx context.Context, trackID string) (model.Track, error) {
	var resp apiTrack
	if err := c.get(ctx, "/tracks/"+url.PathEscape(trackID), nil, &resp); err != nil {
		return model.Track{}, err
	}
	return resp.toModel(), nil
}

// Album fetches an album's metadata and full tracklist.
func (c *Client) Album(ctx context.Context, albumID string) (*model.AlbumDetail, error) {
	var resp struct {
		apiAlbumRef
		Tracks struct {
			Items []apiTrack `json:"items"`
		} `json:"tracks"`
	}
	if err := c.get(ctx, "/albums/"+url.PathEscape(albumID), nil, &resp); err != nil {
		return nil, err
	}

	album := resp.apiAlbumRef.toModel()
	detail := &model.AlbumDetail{
		Album:  album,
		Tracks: make([]model.Track, 0, len(resp.Tracks.Items)),
	}
	for _, item := range resp.Tracks.Items {
		if item.URI == "" {
			continue
		}
		t := item.toModel()
		if t.Album == "" {
			t.Album = album.Name
			t.AlbumURI = album.URI
		}
		if t.CoverURL == "" {
			t.CoverURL = album.CoverURL
		}
		detail.Tracks = append(detail.Tracks, t)
	}
	return detail, nil
}

// Artist fetches an artist's profile, top tracks, and discography concurrently.
func (c *Client) Artist(ctx context.Context, artistID string) (*model.ArtistDetail, error) {
	escaped := url.PathEscape(artistID)
	var (
		profile   apiArtist
		topResp   struct{ Tracks []apiTrack `json:"tracks"` }
		albumResp struct{ Items []apiAlbumRef `json:"items"` }
	)

	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		return c.get(gctx, "/artists/"+escaped, nil, &profile)
	})
	g.Go(func() error {
		return c.get(gctx, "/artists/"+escaped+"/top-tracks", nil, &topResp)
	})
	g.Go(func() error {
		return c.get(gctx, "/artists/"+escaped+"/albums", url.Values{
			"include_groups": {"album,single"},
			"limit":          {"50"},
		}, &albumResp)
	})
	if err := g.Wait(); err != nil {
		return nil, err
	}

	detail := &model.ArtistDetail{
		Artist:    profile.toModel(),
		TopTracks: make([]model.Track, 0, len(topResp.Tracks)),
		Albums:    make([]model.Album, 0, len(albumResp.Items)),
	}
	for _, t := range topResp.Tracks {
		if t.URI != "" {
			detail.TopTracks = append(detail.TopTracks, t.toModel())
		}
	}
	seenAlbum := make(map[string]struct{}, len(albumResp.Items))
	for _, a := range albumResp.Items {
		if a.URI == "" {
			continue
		}
		if _, dup := seenAlbum[a.URI]; dup {
			continue
		}
		seenAlbum[a.URI] = struct{}{}
		detail.Albums = append(detail.Albums, a.toModel())
	}
	return detail, nil
}

// SavedAlbums lists the albums saved in the user's library.
func (c *Client) SavedAlbums(ctx context.Context) ([]model.Album, error) {
	var resp struct {
		Items []struct {
			Album apiAlbumRef `json:"album"`
		} `json:"items"`
	}
	if err := c.get(ctx, "/me/albums", url.Values{"limit": {"50"}}, &resp); err != nil {
		return nil, err
	}
	albums := make([]model.Album, 0, len(resp.Items))
	for _, item := range resp.Items {
		if item.Album.URI != "" {
			albums = append(albums, item.Album.toModel())
		}
	}
	return albums, nil
}

// CheckAlbumSaved reports whether albumID is saved in the user's library.
func (c *Client) CheckAlbumSaved(ctx context.Context, albumID string) (bool, error) {
	var res []bool
	if err := c.get(ctx, "/me/albums/contains", url.Values{"ids": {albumID}}, &res); err != nil {
		return false, err
	}
	if len(res) == 0 {
		return false, nil
	}
	return res[0], nil
}

// SetAlbumSaved saves or removes albumID from the user's library.
func (c *Client) SetAlbumSaved(ctx context.Context, albumID string, saved bool) error {
	method := http.MethodPut
	if !saved {
		method = http.MethodDelete
	}
	return c.doJSON(ctx, method, "/me/albums", url.Values{"ids": {albumID}}, nil, nil)
}

// FollowedArtists lists the artists the user follows.
func (c *Client) FollowedArtists(ctx context.Context) ([]model.Artist, error) {
	var resp struct {
		Artists struct {
			Items []apiArtist `json:"items"`
		} `json:"artists"`
	}
	if err := c.get(ctx, "/me/following", url.Values{"type": {"artist"}, "limit": {"50"}}, &resp); err != nil {
		return nil, err
	}
	artists := make([]model.Artist, 0, len(resp.Artists.Items))
	for _, a := range resp.Artists.Items {
		if a.URI != "" {
			artists = append(artists, a.toModel())
		}
	}
	return artists, nil
}

// CheckArtistFollowed reports whether the user follows artistID.
func (c *Client) CheckArtistFollowed(ctx context.Context, artistID string) (bool, error) {
	var res []bool
	if err := c.get(ctx, "/me/following/contains", url.Values{"type": {"artist"}, "ids": {artistID}}, &res); err != nil {
		return false, err
	}
	if len(res) == 0 {
		return false, nil
	}
	return res[0], nil
}

// SetArtistFollowed follows or unfollows artistID.
func (c *Client) SetArtistFollowed(ctx context.Context, artistID string, followed bool) error {
	method := http.MethodPut
	if !followed {
		method = http.MethodDelete
	}
	return c.doJSON(ctx, method, "/me/following", url.Values{"type": {"artist"}, "ids": {artistID}}, nil, nil)
}

// Home fetches the user's recently played tracks, top tracks, and top artists
// concurrently. Partial failures are tolerated so whichever endpoints succeed
// still populate the Home view.
func (c *Client) Home(ctx context.Context) (*model.HomeData, error) {
	var (
		recentResp struct {
			Items []struct {
				Track apiTrack `json:"track"`
			} `json:"items"`
		}
		topTracksResp struct {
			Items []apiTrack `json:"items"`
		}
		topArtistsResp struct {
			Items []apiArtist `json:"items"`
		}
		recentErr, tracksErr, artistsErr error
	)

	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		recentErr = c.get(ctx, "/me/player/recently-played", url.Values{"limit": {"20"}}, &recentResp)
	}()
	go func() {
		defer wg.Done()
		tracksErr = c.get(ctx, "/me/top/tracks", url.Values{"limit": {"20"}, "time_range": {"short_term"}}, &topTracksResp)
	}()
	go func() {
		defer wg.Done()
		artistsErr = c.get(ctx, "/me/top/artists", url.Values{"limit": {"15"}, "time_range": {"short_term"}}, &topArtistsResp)
	}()
	wg.Wait()

	if recentErr != nil && tracksErr != nil && artistsErr != nil {
		return nil, recentErr
	}

	home := &model.HomeData{}
	seenRecent := make(map[string]struct{}, len(recentResp.Items))
	for _, item := range recentResp.Items {
		if item.Track.URI == "" {
			continue
		}
		if _, dup := seenRecent[item.Track.URI]; dup {
			continue
		}
		seenRecent[item.Track.URI] = struct{}{}
		home.RecentlyPlayed = append(home.RecentlyPlayed, item.Track.toModel())
	}
	for _, t := range topTracksResp.Items {
		if t.URI != "" {
			home.TopTracks = append(home.TopTracks, t.toModel())
		}
	}
	for _, a := range topArtistsResp.Items {
		if a.URI != "" {
			home.TopArtists = append(home.TopArtists, a.toModel())
		}
	}
	return home, nil
}

// Devices returns the user's available Spotify Connect devices.
func (c *Client) Devices(ctx context.Context) ([]model.Device, error) {
	var resp struct {
		Devices []struct {
			ID            string `json:"id"`
			Name          string `json:"name"`
			Type          string `json:"type"`
			IsActive      bool   `json:"is_active"`
			IsRestricted  bool   `json:"is_restricted"`
			VolumePercent int    `json:"volume_percent"`
		} `json:"devices"`
	}
	if err := c.get(ctx, "/me/player/devices", nil, &resp); err != nil {
		return nil, err
	}
	devices := make([]model.Device, 0, len(resp.Devices))
	for _, d := range resp.Devices {
		devices = append(devices, model.Device{
			ID:            d.ID,
			Name:          d.Name,
			Type:          d.Type,
			IsActive:      d.IsActive,
			IsRestricted:  d.IsRestricted,
			VolumePercent: d.VolumePercent,
		})
	}
	return devices, nil
}

// TransferPlayback moves active playback to deviceID.
func (c *Client) TransferPlayback(ctx context.Context, deviceID string, play bool) error {
	body := map[string]any{
		"device_ids": []string{deviceID},
		"play":       play,
	}
	return c.doJSON(ctx, http.MethodPut, "/me/player", nil, body, nil)
}

// CreatePlaylist creates a new playlist for userID.
func (c *Client) CreatePlaylist(ctx context.Context, userID, name, description string, public bool) (model.Playlist, error) {
	var resp apiPlaylist
	body := map[string]any{
		"name":        name,
		"description": description,
		"public":      public,
	}
	if err := c.doJSON(ctx, http.MethodPost, "/users/"+url.PathEscape(userID)+"/playlists", nil, body, &resp); err != nil {
		return model.Playlist{}, err
	}
	return resp.toModel(), nil
}

// EditPlaylist updates a playlist's name and description.
func (c *Client) EditPlaylist(ctx context.Context, playlistID, name, description string) error {
	body := map[string]any{
		"name":        name,
		"description": description,
	}
	return c.doJSON(ctx, http.MethodPut, "/playlists/"+url.PathEscape(playlistID), nil, body, nil)
}

// UnfollowPlaylist deletes (unfollows) a playlist from the user's library.
func (c *Client) UnfollowPlaylist(ctx context.Context, playlistID string) error {
	return c.doJSON(ctx, http.MethodDelete, "/playlists/"+url.PathEscape(playlistID)+"/followers", nil, nil, nil)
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
		ID          string     `json:"id"`
		DisplayName string     `json:"display_name"`
		Images      []apiImage `json:"images"`
	}
	if err := c.get(ctx, "/me", url.Values{}, &resp); err != nil {
		return nil, err
	}

	return &Profile{
		ID:          resp.ID,
		DisplayName: resp.DisplayName,
		ImageURL:    largestImage(resp.Images),
	}, nil
}
