package enrich

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/vishalpatil20/reachwell/internal/config"
)

const (
	maxBodyBytes = 2 * 1024 * 1024 // 2 MiB
	maxRedirects = 3
	maxAddresses = 3
)

var candidatePaths = []string{
	"/",
	"/contact",
	"/contact-us",
	"/about",
	"/about-us",
}

// Fetcher performs polite, bounded HTTP fetches for contact extraction.
type Fetcher struct {
	UserAgent    string
	Client       *http.Client
	PerHostDelay time.Duration

	mu       sync.Mutex
	lastHost map[string]time.Time
}

// NewFetcher creates a Fetcher with the documented User-Agent, 10s timeout,
// same-host redirect limit (max 3), and 1 request/second per host rate limit.
func NewFetcher(unsubscribeAddr string) *Fetcher {
	ua := fmt.Sprintf("%s/1.0 (contact: %s)", config.DisplayName(), strings.TrimSpace(unsubscribeAddr))
	client := &http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return errors.New("too many redirects")
			}
			origHost := strings.ToLower(strings.TrimPrefix(via[0].URL.Hostname(), "www."))
			nextHost := strings.ToLower(strings.TrimPrefix(req.URL.Hostname(), "www."))
			if origHost != nextHost {
				return errors.New("cross-host redirect refused")
			}
			return nil
		},
	}
	return &Fetcher{
		UserAgent:    ua,
		Client:       client,
		PerHostDelay: time.Second,
		lastHost:     map[string]time.Time{},
	}
}

// SiteResult holds the outcome of enriching one website.
type SiteResult struct {
	Addresses   []FoundAddress
	FetchedAny  bool
	LastErrNote string
}

// FetchSite inspects up to 5 pages on baseURL and extracts up to 3 deduplicated
// email addresses.
func (f *Fetcher) FetchSite(ctx context.Context, baseURL string) SiteResult {
	base, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || base.Scheme == "" || base.Host == "" {
		return SiteResult{LastErrNote: "invalid_url"}
	}

	var res SiteResult
	seen := map[string]bool{}
	contactFound200 := false
	aboutFound200 := false

	for _, p := range candidatePaths {
		if len(res.Addresses) >= maxAddresses {
			break
		}
		if p == "/contact-us" && contactFound200 {
			continue
		}
		if p == "/about-us" && aboutFound200 {
			continue
		}

		target := *base
		target.Path = p
		target.RawQuery = ""
		target.Fragment = ""
		pageURL := target.String()

		f.waitHost(ctx, strings.ToLower(target.Hostname()))

		addrs, status, fetchErr := f.fetchPage(ctx, pageURL)
		if fetchErr != nil {
			res.LastErrNote = fetchErr.Error()
			continue
		}
		if status == http.StatusOK {
			res.FetchedAny = true
			if p == "/contact" {
				contactFound200 = true
			}
			if p == "/about" {
				aboutFound200 = true
			}
			for _, a := range addrs {
				if seen[a.Email] {
					continue
				}
				seen[a.Email] = true
				res.Addresses = append(res.Addresses, a)
				if len(res.Addresses) >= maxAddresses {
					break
				}
			}
		}
	}
	return res
}

func (f *Fetcher) fetchPage(ctx context.Context, pageURL string) ([]FoundAddress, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", f.UserAgent)
	req.Header.Set("Accept", "text/html")

	resp, err := f.Client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode, nil
	}

	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if ct != "" && !strings.Contains(ct, "text/html") && !strings.Contains(ct, "application/xhtml+xml") {
		return nil, resp.StatusCode, nil
	}

	limited := io.LimitReader(resp.Body, maxBodyBytes)
	addrs, err := ExtractFromHTML(limited, pageURL)
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return addrs, resp.StatusCode, nil
}

func (f *Fetcher) waitHost(ctx context.Context, host string) {
	if f.PerHostDelay <= 0 {
		return
	}
	f.mu.Lock()
	last, ok := f.lastHost[host]
	now := time.Now()
	var wait time.Duration
	if ok {
		if elapsed := now.Sub(last); elapsed < f.PerHostDelay {
			wait = f.PerHostDelay - elapsed
		}
	}
	f.lastHost[host] = now.Add(wait)
	f.mu.Unlock()

	if wait > 0 {
		t := time.NewTimer(wait)
		defer t.Stop()
		select {
		case <-ctx.Done():
		case <-t.C:
		}
	}
}
