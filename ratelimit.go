package main

import (
	"context"
	"log"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// limiter is a fixed-window counter per key (client IP).
type limiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	hits   map[string]*bucket
}

type bucket struct {
	n     int
	reset time.Time
}

func newLimiter(max int, window time.Duration) *limiter {
	return &limiter{max: max, window: window, hits: map[string]*bucket{}}
}

func (l *limiter) allow(key string) bool {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.hits) > 10000 {
		for k, b := range l.hits {
			if now.After(b.reset) {
				delete(l.hits, k)
			}
		}
	}
	b := l.hits[key]
	if b == nil || now.After(b.reset) {
		b = &bucket{reset: now.Add(l.window)}
		l.hits[key] = b
	}
	if b.n >= l.max {
		return false
	}
	b.n++
	return true
}

// proxyAddrs remembers the addresses PROXY_HOST resolves to. Docker gives a
// container a new address when it is recreated, so an unknown sender makes
// it look the name up again, at most every proxyRelookup.
type proxyAddrs struct {
	mu     sync.Mutex
	host   string
	lookup func(ctx context.Context, host string) ([]string, error)
	addrs  []string
	looked time.Time
	failed string // last lookup problem, logged once
}

const proxyRelookup = 10 * time.Second

func (p *proxyAddrs) has(ip string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if slices.Contains(p.addrs, ip) {
		return true
	}
	if time.Since(p.looked) < proxyRelookup {
		return false
	}
	p.looked = time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	addrs, err := p.lookup(ctx, p.host)
	switch {
	case err != nil:
		if p.failed != err.Error() {
			log.Printf("PROXY_HOST %s: %v", p.host, err)
			p.failed = err.Error()
		}
	default:
		if !slices.Equal(addrs, p.addrs) {
			log.Printf("PROXY_HOST %s is %s", p.host, strings.Join(addrs, ", "))
		}
		p.addrs, p.failed = addrs, ""
	}
	return slices.Contains(p.addrs, ip)
}

// fromProxy reports whether the request's Cloudflare headers can be believed:
// TRUST_PROXY_HEADERS is on and, with PROXY_HOST set, the request came from
// that host. Without PROXY_HOST anyone who reaches the port could set
// CF-Connecting-IP and get past the per-IP limits.
func (a *App) fromProxy(r *http.Request) bool {
	if !a.cfg.TrustProxy {
		return false
	}
	if a.proxy == nil {
		return true
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	return err == nil && a.proxy.has(host)
}

func (a *App) clientIP(r *http.Request) string {
	if a.fromProxy(r) {
		if ip := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); ip != "" {
			return ip
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// visitorRegion is the fallback shipping region for items without one: US
// visitors get the US address, everyone else the Canadian one.
func (a *App) visitorRegion(r *http.Request) string {
	if a.fromProxy(r) && strings.EqualFold(r.Header.Get("CF-IPCountry"), "US") {
		return "US"
	}
	return "CA"
}
