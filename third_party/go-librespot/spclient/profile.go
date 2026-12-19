package spclient

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// ProfileArtist is a recently played artist returned by Spotify's internal
// user-profile-view service.
type ProfileArtist struct {
	URI            string
	Name           string
	ImageURL       string
	FollowersCount int
}

// UserProfile holds the display name, avatar image URL, and recently played
// artists of a Spotify user as returned by Spotify's internal user-profile-view
// endpoint.
type UserProfile struct {
	Name                  string
	ImageURL              string
	RecentlyPlayedArtists []ProfileArtist
}

const maxProfileBody = 2 << 20

func normalizeImageURL(raw string) string {
	imgURL := strings.TrimSpace(raw)
	// Spotify sometimes encodes image references as "spotify:image:<hex>".
	if id, ok := strings.CutPrefix(imgURL, "spotify:image:"); ok && id != "" {
		return "https://i.scdn.co/image/" + id
	}
	return imgURL
}

// UserProfile fetches a user's display name, profile picture URL, and recently
// played artists through spclient's user-profile-view service, avoiding the
// shared-client rate limits on api.spotify.com.
func (c *Spclient) UserProfile(ctx context.Context, username string) (*UserProfile, error) {
	path := "/user-profile-view/v3/profile/" + url.PathEscape(username)
	resp, err := c.Request(ctx, http.MethodGet, path,
		url.Values{
			"playlist_limit": {"0"},
			"artist_limit":   {"25"},
			"episode_limit":  {"0"},
			"market":         {"from_token"},
		},
		http.Header{"Accept": {"application/json"}},
		nil,
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
	}()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("user-profile-view failed with status %d", resp.StatusCode)
	}

	var body struct {
		Name                  string `json:"name"`
		ImageURL              string `json:"image_url"`
		RecentlyPlayedArtists []struct {
			URI            string `json:"uri"`
			Name           string `json:"name"`
			ImageURL       string `json:"image_url"`
			FollowersCount int    `json:"followers_count"`
		} `json:"recently_played_artists"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxProfileBody)).Decode(&body); err != nil {
		return nil, fmt.Errorf("failed decoding user profile: %w", err)
	}

	artists := make([]ProfileArtist, 0, len(body.RecentlyPlayedArtists))
	for _, a := range body.RecentlyPlayedArtists {
		if a.URI == "" && a.Name == "" {
			continue
		}
		artists = append(artists, ProfileArtist{
			URI:            a.URI,
			Name:           strings.TrimSpace(a.Name),
			ImageURL:       normalizeImageURL(a.ImageURL),
			FollowersCount: a.FollowersCount,
		})
	}

	return &UserProfile{
		Name:                  strings.TrimSpace(body.Name),
		ImageURL:              normalizeImageURL(body.ImageURL),
		RecentlyPlayedArtists: artists,
	}, nil
}
