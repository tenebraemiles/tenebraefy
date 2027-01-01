package ui

import (
	"bytes"
	"container/list"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

const (
	// maxCoverBytes bounds a single downloaded cover image.
	maxCoverBytes = 4 << 20
	// coverCacheMaxEntries bounds how many downloaded images stay in memory.
	coverCacheMaxEntries = 64
	// coverCacheMaxBytes caps total in-memory cover art bytes (16 MiB).
	coverCacheMaxBytes = 16 << 20
	// coverFetchTimeout bounds a single image download.
	coverFetchTimeout = 20 * time.Second
)

type coverEntry struct {
	url  string
	data []byte
}

// coverCache downloads cover art and keeps recently used images in a
// byte-budgeted in-memory LRU cache, deduplicating concurrent requests for the
// same URL.
type coverCache struct {
	http *http.Client

	mu         sync.Mutex
	maxEntries int
	maxBytes   int
	usedBytes  int
	byURL      map[string]*list.Element
	order      *list.List

	group singleflight.Group
}

func newCoverCache() *coverCache {
	return newCoverCacheWithLimits(coverCacheMaxEntries, coverCacheMaxBytes)
}

func newCoverCacheWithLimits(maxEntries, maxBytes int) *coverCache {
	return &coverCache{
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
		maxEntries: maxEntries,
		maxBytes:   maxBytes,
		byURL:      make(map[string]*list.Element, maxEntries),
		order:      list.New(),
	}
}

func (c *coverCache) lookup(url string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if elem, ok := c.byURL[url]; ok {
		c.order.MoveToFront(elem)
		return elem.Value.(*coverEntry).data, true
	}
	return nil, false
}

func (c *coverCache) put(url string, data []byte) {
	if len(data) > c.maxBytes {
		return
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if elem, ok := c.byURL[url]; ok {
		entry := elem.Value.(*coverEntry)
		c.usedBytes -= len(entry.data)
		entry.data = data
		c.usedBytes += len(data)
		c.order.MoveToFront(elem)
	} else {
		elem := c.order.PushFront(&coverEntry{url: url, data: data})
		c.byURL[url] = elem
		c.usedBytes += len(data)
	}

	for c.order.Len() > c.maxEntries || c.usedBytes > c.maxBytes {
		oldest := c.order.Back()
		if oldest == nil {
			break
		}
		entry := oldest.Value.(*coverEntry)
		c.order.Remove(oldest)
		delete(c.byURL, entry.url)
		c.usedBytes -= len(entry.data)
	}
}

func (c *coverCache) len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.order.Len()
}

func (c *coverCache) bytesUsed() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.usedBytes
}

func (c *coverCache) get(ctx context.Context, rawURL string) ([]byte, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		return nil, fmt.Errorf("invalid cover url %q", rawURL)
	}
	if data, ok := c.lookup(rawURL); ok {
		return data, nil
	}

	ch := c.group.DoChan(rawURL, func() (any, error) {
		if data, ok := c.lookup(rawURL); ok {
			return data, nil
		}
		fetchCtx, cancel := context.WithTimeout(context.Background(), coverFetchTimeout)
		defer cancel()

		req, err := http.NewRequestWithContext(fetchCtx, http.MethodGet, rawURL, nil)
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
		if resp.ContentLength > maxCoverBytes {
			return nil, fmt.Errorf("cover image exceeds %d bytes", maxCoverBytes)
		}

		// Pre-size buffer from ContentLength when known to avoid repeated slice
		// reallocations during download.
		var buf bytes.Buffer
		if resp.ContentLength > 0 {
			buf.Grow(int(resp.ContentLength))
		}
		if _, err := io.Copy(&buf, io.LimitReader(resp.Body, maxCoverBytes+1)); err != nil {
			return nil, err
		}
		if buf.Len() > maxCoverBytes {
			return nil, fmt.Errorf("cover image exceeds %d bytes", maxCoverBytes)
		}

		// Trim oversized backing capacity so unknown-ContentLength downloads
		// don't pin up to 2x unused memory inside the LRU cache.
		data := buf.Bytes()
		if cap(data) > len(data)+4096 {
			data = bytes.Clone(data)
		}
		c.put(rawURL, data)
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
