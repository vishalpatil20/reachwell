package verify

import (
	"context"
	"net"
	"sort"
	"strings"
	"sync"
)

// Resolver abstracts DNS lookups so tests can inject deterministic answers without network access.
type Resolver interface {
	LookupMX(ctx context.Context, name string) ([]*net.MX, error)
	LookupHost(ctx context.Context, host string) ([]string, error)
}

// MXResult holds the cached outcome of an MX lookup for one domain.
type MXResult struct {
	Host   string
	Status string // "" (ok to probe), "invalid"
	Note   string // "no_mx", "null_mx"
}

// MXCache caches MX lookup results per domain for the lifetime of the process.
type MXCache struct {
	resolver Resolver
	mu       sync.Mutex
	cache    map[string]MXResult
}

// NewMXCache creates an MXCache using r (or net.DefaultResolver if r is nil).
func NewMXCache(r Resolver) *MXCache {
	if r == nil {
		r = net.DefaultResolver
	}
	return &MXCache{
		resolver: r,
		cache:    map[string]MXResult{},
	}
}

// Lookup resolves and caches the lowest-preference MX host for domain.
func (c *MXCache) Lookup(ctx context.Context, domain string) MXResult {
	d := strings.ToLower(strings.TrimSpace(domain))

	c.mu.Lock()
	if res, ok := c.cache[d]; ok {
		c.mu.Unlock()
		return res
	}
	c.mu.Unlock()

	res := c.resolve(ctx, d)

	c.mu.Lock()
	c.cache[d] = res
	c.mu.Unlock()
	return res
}

func (c *MXCache) resolve(ctx context.Context, domain string) MXResult {
	mxs, err := c.resolver.LookupMX(ctx, domain)
	if err == nil && len(mxs) > 0 {
		// RFC 7505 null MX: single record with empty or "." host.
		if len(mxs) == 1 && (strings.TrimSpace(mxs[0].Host) == "" || strings.TrimSpace(mxs[0].Host) == ".") {
			return MXResult{Status: "invalid", Note: "null_mx"}
		}
		sort.Slice(mxs, func(i, j int) bool {
			return mxs[i].Pref < mxs[j].Pref
		})
		for _, mx := range mxs {
			h := strings.TrimSuffix(strings.TrimSpace(mx.Host), ".")
			if h != "" {
				return MXResult{Host: strings.ToLower(h)}
			}
		}
		return MXResult{Status: "invalid", Note: "null_mx"}
	}

	// Fallback: check A / AAAA records.
	addrs, aErr := c.resolver.LookupHost(ctx, domain)
	if aErr == nil && len(addrs) > 0 {
		return MXResult{Host: domain}
	}
	return MXResult{Status: "invalid", Note: "no_mx"}
}
