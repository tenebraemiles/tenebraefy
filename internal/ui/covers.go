package ui

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

// maxCoverBytes bounds a downloaded cover image.
const maxCoverBytes = 4 << 20

// coverCache downloads cover art and keeps it in memory.
type coverCache struct {
	http *http.Client

	mu     sync.Mutex
	images map[string][]byte
}

func newCoverCache() *coverCache {
	return &coverCache{
		http:   &http.Client{Timeout: 15 * time.Second},
		images: map[string][]byte{},
	}
}

func (c *coverCache) get(ctx context.Context, url string) ([]byte, error) {
	c.mu.Lock()
	data, ok := c.images[url]
	c.mu.Unlock()
	if ok {
		return data, nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetching cover: %s", resp.Status)
	}
	data, err = io.ReadAll(io.LimitReader(resp.Body, maxCoverBytes))
	if err != nil {
		return nil, err
	}

	c.mu.Lock()
	c.images[url] = data
	c.mu.Unlock()
	return data, nil
}
