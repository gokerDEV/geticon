package geticon

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	maxHTMLBytes = 512 * 1024  // 512 KB HTML scan cap
	maxIconBytes = 2 * 1024 * 1024 // 2 MB icon cap
	userAgent    = "geticon/2.0 (+https://github.com/gokerDEV/geticon)"
)

// Options configures a Client instance.
type Options struct {
	Timeout      time.Duration
	CacheTTL     time.Duration
	AllowPrivate bool
	ConvertICO   bool
	HTTPClient   *http.Client
}

// IconResult represents a fetched website icon ready to save or serve.
type IconResult struct {
	Domain      string    `json:"domain"`
	SourceURL   string    `json:"source_url"`
	ContentType string    `json:"content_type"`
	Data        []byte    `json:"-"`
	IsFallback  bool      `json:"is_fallback"`
	FetchedAt   time.Time `json:"fetched_at"`
}

// Client discovers, fetches, converts, and caches website icons.
type Client struct {
	http       *http.Client
	cacheTTL   time.Duration
	convertICO bool
	mu         sync.RWMutex
	cache      map[string]IconResult
}

// NewClient creates a new geticon Client with safe defaults.
func NewClient(opts Options) *Client {
	hc := opts.HTTPClient
	if hc == nil {
		hc = NewSafeHTTPClient(opts.Timeout, opts.AllowPrivate)
	}
	ttl := opts.CacheTTL
	if ttl <= 0 {
		ttl = 6 * time.Hour
	}
	return &Client{
		http:       hc,
		cacheTTL:   ttl,
		convertICO: opts.ConvertICO,
		cache:      make(map[string]IconResult),
	}
}

// Discover finds all ranked icon candidates for a domain or URL without
// downloading the icon binaries.
func (c *Client) Discover(ctx context.Context, rawTarget string) ([]Candidate, error) {
	target, err := NormalizeTargetURL(rawTarget)
	if err != nil {
		return nil, err
	}

	var all []Candidate
	seen := make(map[string]struct{})
	add := func(list []Candidate) {
		for _, item := range list {
			if _, ok := seen[item.URL]; ok {
				continue
			}
			seen[item.URL] = struct{}{}
			all = append(all, item)
		}
	}

	body, finalURL, err := c.fetchLimited(ctx, target.String(), maxHTMLBytes)
	if err == nil && len(body) > 0 {
		base := finalURL
		if base == nil {
			base = target
		}
		htmlIcons, manifestURL := ParseHTMLIcons(base, string(body))
		add(htmlIcons)

		if manifestURL != "" {
			if mBody, mFinal, mErr := c.fetchLimited(ctx, manifestURL, 128*1024); mErr == nil {
				mBase := mFinal
				if mBase == nil {
					mBase, _ = url.Parse(manifestURL)
				}
				if mBase != nil {
					add(ParseManifestIcons(mBase, mBody))
				}
			}
		}
	}

	root := &url.URL{Scheme: target.Scheme, Host: target.Host, Path: "/"}
	add([]Candidate{
		{URL: root.ResolveReference(&url.URL{Path: "/favicon.svg"}).String(), Rel: "icon", Type: "image/svg+xml", Source: "fallback", Score: 30},
		{URL: root.ResolveReference(&url.URL{Path: "/apple-touch-icon.png"}).String(), Rel: "apple-touch-icon", Type: "image/png", Source: "fallback", Score: 25},
		{URL: root.ResolveReference(&url.URL{Path: "/favicon.ico"}).String(), Rel: "icon", Type: "image/x-icon", Source: "fallback", Score: 10},
	})

	SortCandidates(all)
	return all, nil
}

// Fetch discovers and downloads the highest-quality icon for rawTarget.
// Falls back to a crisp deterministic SVG monogram if no icon can be retrieved.
func (c *Client) Fetch(ctx context.Context, rawTarget string) (IconResult, error) {
	target, err := NormalizeTargetURL(rawTarget)
	if err != nil {
		return IconResult{}, err
	}
	cacheKey := strings.ToLower(strings.TrimPrefix(target.Host, "www."))
	host := strings.ToLower(strings.TrimPrefix(target.Hostname(), "www."))

	if cached, ok := c.getCache(cacheKey); ok {
		return cached, nil
	}

	candidates, err := c.Discover(ctx, target.String())
	if err != nil {
		return IconResult{}, err
	}

	for _, cand := range candidates {
		data, ct, fetchErr := c.fetchBinary(ctx, cand.URL)
		if fetchErr != nil || len(data) == 0 {
			continue
		}
		if !looksLikeIcon(ct, data) {
			continue
		}
		if c.convertICO && isICO(ct, cand.URL, data) {
			if pngBytes, _, _, convErr := ExtractPNGFromICO(data); convErr == nil {
				data = pngBytes
				ct = "image/png"
			}
		}
		res := IconResult{
			Domain:      host,
			SourceURL:   cand.URL,
			ContentType: normalizeContentType(ct, cand.URL, data),
			Data:        data,
			IsFallback:  false,
			FetchedAt:   time.Now().UTC(),
		}
		c.setCache(cacheKey, res)
		return res, nil
	}

	// Deterministic monochrome monogram SVG fallback
	res := IconResult{
		Domain:      host,
		SourceURL:   "",
		ContentType: "image/svg+xml",
		Data:        []byte(FallbackMonogramSVG(host)),
		IsFallback:  true,
		FetchedAt:   time.Now().UTC(),
	}
	c.setCache(cacheKey, res)
	return res, nil
}

// FallbackMonogramSVG generates a crisp minimal 64x64 SVG monogram for a domain.
func FallbackMonogramSVG(host string) string {
	clean := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(host)), "www.")
	letter := "?"
	for _, r := range clean {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			letter = strings.ToUpper(string(r))
			break
		}
	}
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" width="64" height="64"><rect width="64" height="64" rx="14" fill="#111113"/><text x="32" y="34" text-anchor="middle" dominant-baseline="central" fill="#f4f4f5" font-family="system-ui,sans-serif" font-size="30" font-weight="600">%s</text></svg>`, letter)
}

func (c *Client) getCache(host string) (IconResult, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	item, ok := c.cache[host]
	if !ok || time.Since(item.FetchedAt) > c.cacheTTL {
		return IconResult{}, false
	}
	return item, true
}

func (c *Client) setCache(host string, item IconResult) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.cache) > 512 {
		c.cache = make(map[string]IconResult)
	}
	c.cache[host] = item
}

func (c *Client) fetchLimited(ctx context.Context, target string, limit int64) ([]byte, *url.URL, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/json,*/*;q=0.8")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, resp.Request.URL, fmt.Errorf("http %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	return data, resp.Request.URL, err
}

func (c *Client) fetchBinary(ctx context.Context, target string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "image/*,*/*;q=0.5")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("http %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxIconBytes))
	return data, resp.Header.Get("Content-Type"), err
}

func looksLikeIcon(ct string, data []byte) bool {
	lct := strings.ToLower(ct)
	if strings.Contains(lct, "text/html") {
		return false
	}
	if strings.HasPrefix(lct, "image/") || strings.Contains(lct, "icon") {
		return true
	}
	sniff := strings.ToLower(http.DetectContentType(data))
	if strings.HasPrefix(sniff, "image/") {
		return true
	}
	trim := strings.TrimSpace(string(data[:min(256, len(data))]))
	return strings.HasPrefix(trim, "<svg") || strings.Contains(trim, "<svg ")
}

func isICO(ct, rawURL string, data []byte) bool {
	if len(data) >= 4 && data[0] == 0 && data[1] == 0 && data[2] == 1 && data[3] == 0 {
		return true
	}
	lct := strings.ToLower(ct)
	return strings.Contains(lct, "x-icon") || strings.Contains(lct, "vnd.microsoft.icon") || strings.HasSuffix(strings.ToLower(rawURL), ".ico")
}

func normalizeContentType(ct, rawURL string, data []byte) string {
	base := strings.TrimSpace(strings.Split(ct, ";")[0])
	if strings.HasPrefix(strings.ToLower(base), "image/") {
		return base
	}
	trim := strings.TrimSpace(string(data[:min(256, len(data))]))
	if strings.HasPrefix(trim, "<svg") || strings.Contains(trim, "<svg ") {
		return "image/svg+xml"
	}
	if isICO(ct, rawURL, data) {
		return "image/x-icon"
	}
	return http.DetectContentType(data)
}
