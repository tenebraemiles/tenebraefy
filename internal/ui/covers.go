package ui

import (
	"bytes"
	"container/list"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/tenebraemiles/tenebraefy/internal/fsutil"
)

const (
	// maxCoverBytes bounds a single downloaded cover image.
	maxCoverBytes = 4 << 20
	// coverCacheMaxEntries bounds how many downloaded images stay in memory.
	coverCacheMaxEntries = 256
	// coverCacheMaxBytes caps total in-memory cover art bytes (32 MiB).
	coverCacheMaxBytes = 32 << 20
	// coverDiskMaxBytes and coverDiskMaxFiles bound the persistent cover cache.
	coverDiskMaxBytes = 64 << 20
	coverDiskMaxFiles = 600
	// coverFetchTimeout bounds a single image download.
	coverFetchTimeout = 20 * time.Second
)

type coverEntry struct {
	url  string
	data []byte
}

// coverCache downloads cover art and keeps recently used images in a
// byte-budgeted in-memory LRU cache backed by an optional on-disk cache,
// deduplicating concurrent requests for the same URL.
type coverCache struct {
	http    *http.Client
	diskDir string
	diskSem chan struct{}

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

func newCoverCacheWithDir(cacheDir string) *coverCache {
	c := newCoverCacheWithLimits(coverCacheMaxEntries, coverCacheMaxBytes)
	if cacheDir != "" {
		c.diskDir = filepath.Join(cacheDir, "covers")
		go pruneCoverDiskCache(c.diskDir, coverDiskMaxFiles, coverDiskMaxBytes)
	}
	return c
}

func newCoverCacheWithLimits(maxEntries, maxBytes int) *coverCache {
	return &coverCache{
		diskSem: make(chan struct{}, 4),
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
				MaxIdleConns:        16,
				MaxIdleConnsPerHost: 12,
				IdleConnTimeout:     45 * time.Second,
				TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
			},
		},
		maxEntries: maxEntries,
		maxBytes:   maxBytes,
		byURL:      make(map[string]*list.Element, maxEntries),
		order:      list.New(),
	}
}

func (c *coverCache) diskPath(rawURL string) string {
	if c.diskDir == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(rawURL))
	return filepath.Join(c.diskDir, hex.EncodeToString(sum[:])+".img")
}

func (c *coverCache) readDisk(rawURL string) ([]byte, bool) {
	p := c.diskPath(rawURL)
	if p == "" {
		return nil, false
	}
	info, err := os.Stat(p)
	if err != nil || info.IsDir() || info.Size() <= 0 || info.Size() > maxCoverBytes {
		return nil, false
	}
	data, err := os.ReadFile(p)
	if err != nil || len(data) == 0 || len(data) > maxCoverBytes {
		return nil, false
	}
	return data, true
}

func (c *coverCache) writeDiskAsync(rawURL string, data []byte) {
	p := c.diskPath(rawURL)
	if p == "" || len(data) == 0 || len(data) > maxCoverBytes {
		return
	}
	// Bound concurrent background disk writes; skip non-blocking if saturated
	// (cover stays cached in RAM and will persist on next miss).
	select {
	case c.diskSem <- struct{}{}:
		go func() {
			defer func() { <-c.diskSem }()
			_ = fsutil.WriteFileAtomic(p, data)
		}()
	default:
	}
}

// pruneCoverDiskCache keeps the on-disk cover directory bounded by total file
// count and byte budget, evicting the oldest files first.
func pruneCoverDiskCache(dir string, maxFiles int, maxBytes int64) {
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) == 0 {
		return
	}
	type diskFile struct {
		path    string
		size    int64
		modTime time.Time
	}
	files := make([]diskFile, 0, len(entries))
	var total int64
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		total += info.Size()
		files = append(files, diskFile{
			path:    filepath.Join(dir, e.Name()),
			size:    info.Size(),
			modTime: info.ModTime(),
		})
	}
	if len(files) <= maxFiles && total <= maxBytes {
		return
	}
	slices.SortFunc(files, func(a, b diskFile) int {
		return a.modTime.Compare(b.modTime)
	})
	remaining := len(files)
	for _, f := range files {
		if remaining <= maxFiles && total <= maxBytes {
			break
		}
		if os.Remove(f.path) == nil {
			remaining--
			total -= f.size
		}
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
		if data, ok := c.readDisk(rawURL); ok {
			c.put(rawURL, data)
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
		c.writeDiskAsync(rawURL, data)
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
