// Package lyrics fetches synced and plain song lyrics from LRCLIB
// (https://lrclib.net), a free public lyrics database used when Spotify's
// undocumented color-lyrics endpoint is unavailable or refuses the session.
package lyrics

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tenebraemiles/tenebraefy/internal/model"
)

const (
	defaultBaseURL  = "https://lrclib.net"
	userAgent       = "tenebraefy (https://github.com/tenebraemiles/tenebraefy)"
	maxResponseSize = 2 << 20
	providerName    = "LRCLIB"
)

// ErrNotFound reports that no lyrics exist for the requested track (including
// instrumental tracks).
var ErrNotFound = errors.New("no lyrics found")

// Client queries an LRCLIB-compatible server.
type Client struct {
	http    *http.Client
	baseURL string
}

// New returns a Client talking to lrclib.net.
func New() *Client {
	return &Client{
		http: &http.Client{
			Timeout: 15 * time.Second,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 5 {
					return errors.New("stopped after 5 redirects")
				}
				if req.URL.Scheme != "https" && req.URL.Scheme != "http" {
					return fmt.Errorf("disallowed redirect scheme %q", req.URL.Scheme)
				}
				return nil
			},
			Transport: &http.Transport{
				MaxIdleConns:        8,
				MaxIdleConnsPerHost: 4,
				IdleConnTimeout:     30 * time.Second,
				TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
			},
		},
		baseURL: defaultBaseURL,
	}
}

type record struct {
	TrackName    string  `json:"trackName"`
	ArtistName   string  `json:"artistName"`
	AlbumName    string  `json:"albumName"`
	Duration     float64 `json:"duration"`
	Instrumental bool    `json:"instrumental"`
	PlainLyrics  string  `json:"plainLyrics"`
	SyncedLyrics string  `json:"syncedLyrics"`
}

// Fetch looks up lyrics for track. It tries an exact signature match first
// (/api/get) and falls back to /api/search when Spotify's edition metadata
// (such as remaster suffixes or featured artists) prevents an exact hit.
func (c *Client) Fetch(ctx context.Context, track model.Track) (*model.Lyrics, error) {
	name := strings.TrimSpace(track.Name)
	if name == "" || len(track.Artists) == 0 {
		return nil, ErrNotFound
	}
	artist := strings.TrimSpace(track.Artists[0])
	if artist == "" {
		artist = strings.TrimSpace(track.ArtistNames())
	}
	if artist == "" {
		return nil, ErrNotFound
	}
	durationSec := int(math.Round(float64(track.DurationMs) / 1000.0))

	rec, err := c.getExact(ctx, name, artist, strings.TrimSpace(track.Album), durationSec)
	if err == nil {
		if l := recordToLyrics(rec); l != nil {
			return l, nil
		}
		return nil, ErrNotFound
	}
	if !errors.Is(err, ErrNotFound) {
		return nil, err
	}

	// Exact match missed (often due to album/remaster naming differences).
	// Search by track and primary artist and pick the best matching record.
	rec, err = c.searchBest(ctx, name, artist, durationSec)
	if err != nil && errors.Is(err, ErrNotFound) {
		if cleaned := cleanTitle(name); cleaned != "" && cleaned != name {
			rec, err = c.searchBest(ctx, cleaned, artist, durationSec)
		}
	}
	if err != nil {
		return nil, err
	}
	if l := recordToLyrics(rec); l != nil {
		return l, nil
	}
	return nil, ErrNotFound
}

func (c *Client) getExact(ctx context.Context, trackName, artistName, albumName string, durationSec int) (*record, error) {
	params := url.Values{
		"track_name":  {trackName},
		"artist_name": {artistName},
	}
	if albumName != "" {
		params.Set("album_name", albumName)
	}
	if durationSec > 0 {
		params.Set("duration", strconv.Itoa(durationSec))
	}

	var rec record
	if err := c.getJSON(ctx, "/api/get", params, &rec); err != nil {
		return nil, err
	}
	return &rec, nil
}

func (c *Client) searchBest(ctx context.Context, trackName, artistName string, durationSec int) (*record, error) {
	params := url.Values{
		"track_name":  {trackName},
		"artist_name": {artistName},
	}

	var results []record
	if err := c.getJSON(ctx, "/api/search", params, &results); err != nil {
		return nil, err
	}
	if len(results) == 0 {
		return nil, ErrNotFound
	}

	var best *record
	bestScore := math.Inf(-1)
	for i := range results {
		r := &results[i]
		hasSynced := strings.TrimSpace(r.SyncedLyrics) != ""
		hasPlain := strings.TrimSpace(r.PlainLyrics) != ""
		if !r.Instrumental && !hasSynced && !hasPlain {
			continue
		}

		score := 0.0
		if durationSec > 0 && r.Duration > 0 {
			diff := math.Abs(r.Duration - float64(durationSec))
			if diff > 15 {
				continue
			}
			// Strongly prefer closer durations (within ±2s is essentially exact).
			score -= diff * 2
		}
		if hasSynced {
			score += 100
		} else if hasPlain {
			score += 50
		}
		if strings.EqualFold(strings.TrimSpace(r.TrackName), trackName) {
			score += 15
		}
		if strings.EqualFold(strings.TrimSpace(r.ArtistName), artistName) {
			score += 15
		}

		if score > bestScore {
			bestScore = score
			best = r
		}
	}
	if best == nil {
		return nil, ErrNotFound
	}
	return best, nil
}

func (c *Client) getJSON(ctx context.Context, path string, params url.Values, out any) error {
	reqURL := c.baseURL + path
	if len(params) > 0 {
		reqURL += "?" + params.Encode()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
	}()

	switch resp.StatusCode {
	case http.StatusOK:
		return json.NewDecoder(io.LimitReader(resp.Body, maxResponseSize)).Decode(out)
	case http.StatusNotFound:
		return ErrNotFound
	default:
		return fmt.Errorf("lrclib %s: %s", path, resp.Status)
	}
}

func recordToLyrics(r *record) *model.Lyrics {
	if r == nil || r.Instrumental {
		return nil
	}
	if lines := parseLRC(r.SyncedLyrics); len(lines) > 0 {
		return &model.Lyrics{
			Synced:   true,
			Lines:    lines,
			Provider: providerName,
		}
	}
	if lines := parsePlain(r.PlainLyrics); len(lines) > 0 {
		return &model.Lyrics{
			Synced:   false,
			Lines:    lines,
			Provider: providerName,
		}
	}
	return nil
}

// parseLRC decodes LRC-formatted synchronized lyrics into sorted LyricsLines.
// It supports [mm:ss.xx], [mm:ss.xxx], [mm:ss.x] and [mm:ss] timestamps,
// multiple timestamps per line, and the [offset:ms] header tag.
func parseLRC(raw string) []model.LyricsLine {
	if strings.TrimSpace(raw) == "" {
		return nil
	}

	var offsetMs int64
	var lines []model.LyricsLine
	needsSort := false
	var lastStart int64 = -1

	for line := range strings.SplitSeq(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		// Parse all leading [tag] brackets on the line.
		var stamps []int64
		rest := line
		for strings.HasPrefix(rest, "[") {
			closeIdx := strings.IndexByte(rest, ']')
			if closeIdx < 0 {
				break
			}
			tag := rest[1:closeIdx]
			if ms, ok := parseLRCTimestamp(tag); ok {
				stamps = append(stamps, ms)
				rest = rest[closeIdx+1:]
				continue
			}
			if key, val, ok := strings.Cut(tag, ":"); ok && strings.EqualFold(strings.TrimSpace(key), "offset") {
				if v, err := strconv.ParseInt(strings.TrimSpace(val), 10, 64); err == nil {
					offsetMs = v
				}
				rest = ""
				break
			}
			// Other LRC metadata tag like [ar:...], [ti:...], skip line if no timestamps.
			if len(stamps) == 0 {
				rest = ""
			}
			break
		}

		if len(stamps) == 0 {
			continue
		}

		text := strings.TrimSpace(rest)
		for _, ms := range stamps {
			start := max(ms+offsetMs, 0)
			if start < lastStart {
				needsSort = true
			}
			lastStart = start
			lines = append(lines, model.LyricsLine{StartMs: start, Text: text})
		}
	}

	if needsSort {
		slices.SortStableFunc(lines, func(a, b model.LyricsLine) int {
			switch {
			case a.StartMs < b.StartMs:
				return -1
			case a.StartMs > b.StartMs:
				return 1
			default:
				return 0
			}
		})
	}
	return lines
}

// parseLRCTimestamp parses "mm:ss", "mm:ss.x", "mm:ss.xx" or "mm:ss.xxx".
func parseLRCTimestamp(s string) (int64, bool) {
	minStr, secPart, ok := strings.Cut(s, ":")
	if !ok || minStr == "" || secPart == "" {
		return 0, false
	}
	mins, err := strconv.ParseInt(minStr, 10, 64)
	if err != nil || mins < 0 {
		return 0, false
	}

	secStr, fracStr, hasFrac := strings.Cut(secPart, ".")
	secs, err := strconv.ParseInt(secStr, 10, 64)
	if err != nil || secs < 0 || secs >= 60 {
		return 0, false
	}

	var fracMs int64
	if hasFrac {
		if fracStr == "" {
			return 0, false
		}
		if len(fracStr) > 3 {
			fracStr = fracStr[:3]
		}
		v, err := strconv.ParseInt(fracStr, 10, 64)
		if err != nil || v < 0 {
			return 0, false
		}
		switch len(fracStr) {
		case 1:
			fracMs = v * 100
		case 2:
			fracMs = v * 10
		case 3:
			fracMs = v
		}
	}

	return (mins*60+secs)*1000 + fracMs, true
}

func parsePlain(raw string) []model.LyricsLine {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	var lines []model.LyricsLine
	for line := range strings.SplitSeq(trimmed, "\n") {
		lines = append(lines, model.LyricsLine{Text: strings.TrimSpace(line)})
	}
	return lines
}

// cleanTitle removes common Spotify edition suffixes such as " - 2011 Remaster",
// " (Remastered)" or " (feat. ...)" so a fallback search can still match.
func cleanTitle(title string) string {
	s := title
	if idx := strings.Index(s, " - "); idx > 0 {
		suffix := strings.ToLower(s[idx+3:])
		if strings.Contains(suffix, "remaster") ||
			strings.Contains(suffix, "radio edit") ||
			strings.Contains(suffix, "single version") ||
			strings.Contains(suffix, "album version") ||
			strings.Contains(suffix, "mono") ||
			strings.Contains(suffix, "stereo") ||
			strings.Contains(suffix, "deluxe") ||
			strings.Contains(suffix, "live") ||
			strings.Contains(suffix, "bonus") {
			s = strings.TrimSpace(s[:idx])
		}
	}
	for _, pair := range [][2]byte{{'(', ')'}, {'[', ']'}} {
		if open := strings.LastIndexByte(s, pair[0]); open > 0 && strings.HasSuffix(s, string(pair[1])) {
			inside := strings.ToLower(s[open+1 : len(s)-1])
			if strings.Contains(inside, "feat.") ||
				strings.Contains(inside, "ft.") ||
				strings.Contains(inside, "with ") ||
				strings.Contains(inside, "remaster") ||
				strings.Contains(inside, "deluxe") ||
				strings.Contains(inside, "version") ||
				strings.Contains(inside, "edit") {
				s = strings.TrimSpace(s[:open])
			}
		}
	}
	return s
}
