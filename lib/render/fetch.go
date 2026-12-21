package render

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"
)

const (
	maxFetchBytes   = 8 << 20
	fetchCacheTTL   = 15 * time.Minute
	fetchCacheLimit = 32
)

// Fetch downloads an https: image, bounded by the fetch timeout and a size
// limit. Successful responses are cached by URL for a few minutes, so
// re-rendering a screen does not hit the upstream every time.
func (r *Renderer) Fetch(ctx context.Context, rawURL string) ([]byte, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	if u.Scheme != "https" {
		return nil, fmt.Errorf("only https: URLs can be fetched, got %q", u.Scheme+":")
	}
	if data, ok := r.cache.get(rawURL); ok {
		return data, nil
	}

	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, r.fetchError(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch failed: HTTP %d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxFetchBytes+1))
	if err != nil {
		return nil, r.fetchError(err)
	}
	if len(data) > maxFetchBytes {
		return nil, fmt.Errorf("fetch failed: image is larger than %d MB", maxFetchBytes>>20)
	}
	r.cache.put(rawURL, data)
	return data, nil
}

func (r *Renderer) fetchError(err error) error {
	var ne net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()) {
		return fmt.Errorf("fetch timed out after %s", r.timeout)
	}
	return fmt.Errorf("fetch failed: %w", err)
}

func (r *Renderer) httpsScheme(req ImageRequest) (image.Image, error) {
	data, err := r.Fetch(context.Background(), req.Raw)
	if err != nil {
		return nil, err
	}
	return rasterImage(data, req)
}

// fetchCache is a small TTL cache of fetched bytes by URL.
type fetchCache struct {
	mu      sync.Mutex
	entries map[string]fetchEntry
}

type fetchEntry struct {
	data []byte
	at   time.Time
}

func newFetchCache() *fetchCache { return &fetchCache{entries: map[string]fetchEntry{}} }

func (c *fetchCache) get(key string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	if !ok || time.Since(e.at) > fetchCacheTTL {
		delete(c.entries, key)
		return nil, false
	}
	return e.data, true
}

func (c *fetchCache) put(key string, data []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.entries) >= fetchCacheLimit {
		var oldest string
		for k, e := range c.entries {
			if oldest == "" || e.at.Before(c.entries[oldest].at) {
				oldest = k
			}
		}
		delete(c.entries, oldest)
	}
	c.entries[key] = fetchEntry{data: data, at: time.Now()}
}
