package ui

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	lru "github.com/hashicorp/golang-lru/v2"
	"golang.org/x/sync/singleflight"
)

const (
	// maxCoverBytes bounds a downloaded cover image.
	maxCoverBytes = 4 << 20
	// coverCacheSize bounds how many downloaded images stay in memory.
	coverCacheSize = 64
	// coverFetchTimeout bounds a single image download.
	coverFetchTimeout = 20 * time.Second
)

// coverCache downloads cover art and keeps recently used images in a bounded
// in-memory LRU cache, deduplicating concurrent requests for the same URL.
type coverCache struct {
	http   *http.Client
	images *lru.Cache[string, []byte]
	group  singleflight.Group
}

func newCoverCache() *coverCache {
	cache, _ := lru.New[string, []byte](coverCacheSize)
	return &coverCache{
		http: &http.Client{
			Timeout: 15 * time.Second,
			Transport: &http.Transport{
				MaxIdleConns:        8,
				MaxIdleConnsPerHost: 4,
				IdleConnTimeout:     30 * time.Second,
			},
		},
		images: cache,
	}
}

func (c *coverCache) get(ctx context.Context, url string) ([]byte, error) {
	if data, ok := c.images.Get(url); ok {
		return data, nil
	}

	ch := c.group.DoChan(url, func() (any, error) {
		if data, ok := c.images.Get(url); ok {
			return data, nil
		}
		fetchCtx, cancel := context.WithTimeout(context.Background(), coverFetchTimeout)
		defer cancel()

		req, err := http.NewRequestWithContext(fetchCtx, http.MethodGet, url, nil)
		if err != nil {
			return nil, err
		}
		resp, err := c.http.Do(req)
		if err != nil {
			return nil, err
		}
		defer func() {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
		}()

		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("fetching cover: %s", resp.Status)
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, maxCoverBytes+1))
		if err != nil {
			return nil, err
		}
		if len(data) > maxCoverBytes {
			return nil, fmt.Errorf("cover image exceeds %d bytes", maxCoverBytes)
		}

		c.images.Add(url, data)
		return data, nil
	})

	select {
	case res := <-ch:
		if res.Err != nil {
			return nil, res.Err
		}
		return res.Val.([]byte), nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
