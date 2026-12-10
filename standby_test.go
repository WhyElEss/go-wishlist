package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// A standby has no admin pages; the public pages work as usual.
func TestStandbyHasNoAdmin(t *testing.T) {
	_, a := newTestApp(t)
	a.cfg.Standby = true
	h := a.routes()
	for _, c := range []struct {
		method, path string
		want         int
	}{
		{"GET", "/admin", http.StatusNotFound},
		{"GET", "/admin/login", http.StatusNotFound},
		{"POST", "/admin/login", http.StatusNotFound},
		{"GET", "/admin/settings", http.StatusNotFound},
		{"GET", "/", http.StatusOK},
		{"GET", "/healthz", http.StatusOK},
	} {
		r := httptest.NewRequest(c.method, c.path, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("%s %s: %d, want %d", c.method, c.path, w.Code, c.want)
		}
	}
}

// Without STANDBY the admin login page is there.
func TestPrimaryHasAdmin(t *testing.T) {
	_, a := newTestApp(t)
	r := httptest.NewRequest("GET", "/admin/login", nil)
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Errorf("GET /admin/login: %d, want 200", w.Code)
	}
}

// A standby starts no background work. The sweeper alone would run until the
// context ends, so with the context left open a started job keeps the wait
// from finishing.
func TestStandbyStartsNoJobs(t *testing.T) {
	_, a := newTestApp(t)
	a.cfg.Standby = true
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.startJobs(ctx)
	wctx, wcancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer wcancel()
	if !a.waitBackground(wctx) {
		t.Fatal("background work running on a standby")
	}
}

// The standby's own hostname (any host but BASE_URL's) is not indexed;
// BASE_URL's host is, and the closed paths keep their own header.
func TestOtherHostsNotIndexed(t *testing.T) {
	_, a := newTestApp(t)
	a.cfg.BaseURL = "https://wishlist.example.com"
	h := a.routes()
	for _, c := range []struct{ host, path, want string }{
		{"wishlist.example.com", "/", ""},
		{"WISHLIST.example.com", "/", ""},
		{"wishlist-amsterdam.example.com", "/", "noindex"},
		{"192.168.2.110:8095", "/", "noindex"},
		{"wishlist.example.com", "/admin/login", "noindex, nofollow"},
		{"wishlist-amsterdam.example.com", "/admin/login", "noindex, nofollow"},
	} {
		r := httptest.NewRequest("GET", c.path, nil)
		r.Host = c.host
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if got := w.Header().Get("X-Robots-Tag"); got != c.want {
			t.Errorf("%s%s: X-Robots-Tag %q, want %q", c.host, c.path, got, c.want)
		}
	}
}

// Without BASE_URL there is no other host to tell apart.
func TestNoBaseURLIndexed(t *testing.T) {
	_, a := newTestApp(t)
	r := httptest.NewRequest("GET", "/", nil)
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, r)
	if got := w.Header().Get("X-Robots-Tag"); got != "" {
		t.Errorf("X-Robots-Tag %q without BASE_URL", got)
	}
}
