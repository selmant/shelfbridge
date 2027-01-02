package sources

import (
	"context"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/selmant/shelfbridge/internal/config"
)

type HTTPClient struct {
	client *http.Client
	ua     string
}

func NewHTTPClient(cfg config.Config) *HTTPClient {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if cfg.HTTPProxy != "" {
		if u, err := url.Parse(cfg.HTTPProxy); err == nil {
			transport.Proxy = http.ProxyURL(u)
		}
	}
	return &HTTPClient{
		client: &http.Client{
			Timeout:   cfg.SearchTimeout,
			Transport: loggingTransport{next: transport},
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 10 {
					return http.ErrUseLastResponse
				}
				return nil
			},
		},
		ua: cfg.HTTPUserAgent,
	}
}

func (c *HTTPClient) Do(req *http.Request) (*http.Response, error) {
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", c.ua)
	}
	return c.client.Do(req)
}

func (c *HTTPClient) Client() *http.Client {
	return c.client
}

func (c *HTTPClient) Get(ctx context.Context, rawURL string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	return c.Do(req)
}

type RateLimiter struct {
	mu       sync.Mutex
	interval time.Duration
	last     time.Time
}

func NewRateLimiter(interval time.Duration) *RateLimiter {
	return &RateLimiter{interval: interval}
}

func (r *RateLimiter) Wait() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.last.IsZero() {
		r.last = time.Now()
		return
	}
	wait := r.interval - time.Since(r.last)
	if wait > 0 {
		time.Sleep(wait)
	}
	r.last = time.Now()
}
