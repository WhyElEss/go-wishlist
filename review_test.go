package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestCanonical(t *testing.T) {
	srv, app := newTestApp(t)
	app.cfg.BaseURL = "https://wishlist.example"
	app.store.update(func(d *Data) error {
		d.Items = []*Item{{ID: "g1", URL: "https://shop.example/kettle", Title: "Kettle", Quantity: 1, Status: statusActive}}
		return nil
	})
	get := func(path string) (int, string) {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, body(t, resp)
	}
	for path, want := range map[string]string{
		"/":             "https://wishlist.example/",
		"/?m=cancelled": "https://wishlist.example/",
		"/item/g1":      "https://wishlist.example/item/g1",
		"/item/g1?x=1":  "https://wishlist.example/item/g1",
	} {
		_, page := get(path)
		if !strings.Contains(page, `<link rel="canonical" href="`+want+`">`) || !strings.Contains(page, `<meta property="og:url" content="`+want+`">`) {
			t.Errorf("%s: canonical and og:url should be %s", path, want)
		}
	}
	if _, page := get("/item/g1"); !strings.Contains(page, `<meta property="og:description" content="Kettle — shop.example">`) {
		t.Error("a gift page should describe the gift")
	}
	for _, path := range []string{"/item/nope", "/admin/login"} {
		if _, page := get(path); strings.Contains(page, `rel="canonical"`) {
			t.Errorf("%s has a canonical link", path)
		}
	}
}

func TestAddressTabsARIA(t *testing.T) {
	srv, app := newTestApp(t)
	app.store.update(func(d *Data) error {
		d.Settings.AddrUS = Address{Name: "Me", City: "Sanborn", Country: "US"}
		d.Settings.AddrCA = Address{Name: "Me", City: "Toronto", Country: "CA"}
		d.Items = []*Item{
			{ID: "auto", URL: "https://shop.example/a", Title: "A", Quantity: 1, Status: statusActive},
			{ID: "us", URL: "https://shop.example/b", Title: "B", Region: "US", Quantity: 1, Status: statusActive},
		}
		return nil
	})
	reserve := func(id string) string {
		c := newClient(t)
		resp, err := c.PostForm(srv.URL+"/item/"+id+"/reserve", nil)
		if err != nil {
			t.Fatal(err)
		}
		return body(t, resp)
	}
	page := reserve("auto")
	for _, want := range []string{
		`role="tablist"`,
		`role="tab" id="tab-US" aria-controls="panel-US" aria-selected="false" tabindex="-1"`,
		`role="tab" id="tab-CA" aria-controls="panel-CA" aria-selected="true" tabindex="0"`,
		`role="tabpanel" id="panel-US" aria-labelledby="tab-US" hidden`,
		`role="tabpanel" id="panel-CA" aria-labelledby="tab-CA">`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("reservation page lacks %s", want)
		}
	}
	// One fixed address: no tabs at all, so no tab roles either.
	if page := reserve("us"); strings.Contains(page, `role="tab`) {
		t.Error("a fixed-region gift shows tab roles")
	}
	js, _ := assets.ReadFile("static/app.js")
	for _, want := range []string{`setAttribute("aria-selected"`, "ArrowRight", "ArrowLeft"} {
		if !strings.Contains(string(js), want) {
			t.Errorf("app.js lacks %s", want)
		}
	}
}

func TestProxyHeadersOnlyFromProxy(t *testing.T) {
	_, app := newTestApp(t)
	var lookups int32
	ip := "172.18.0.5"
	app.proxy = &proxyAddrs{host: "cloudflared-x", lookup: func(ctx context.Context, host string) ([]string, error) {
		atomic.AddInt32(&lookups, 1)
		if host != "cloudflared-x" {
			return nil, errors.New("unknown host")
		}
		return []string{ip}, nil
	}}
	req := func(remote string) *http.Request {
		r, _ := http.NewRequest(http.MethodGet, "http://x/", nil)
		r.RemoteAddr = remote + ":40000"
		r.Header.Set("CF-Connecting-IP", "203.0.113.7")
		r.Header.Set("CF-IPCountry", "US")
		return r
	}
	if got := app.clientIP(req("172.18.0.5")); got != "203.0.113.7" {
		t.Errorf("from the tunnel: client IP %s, want the CF one", got)
	}
	if got, region := app.clientIP(req("192.168.2.84")), app.visitorRegion(req("192.168.2.84")); got != "192.168.2.84" || region != "CA" {
		t.Errorf("from the LAN: client IP %s region %s; CF headers must be ignored", got, region)
	}
	// Unknown senders do not trigger a lookup on every request.
	n := atomic.LoadInt32(&lookups)
	for i := 0; i < 5; i++ {
		app.clientIP(req("192.168.2.84"))
	}
	if atomic.LoadInt32(&lookups) != n {
		t.Error("looked the proxy up again within proxyRelookup")
	}
	// The tunnel container got a new address: found after the next lookup.
	ip = "172.18.0.9"
	app.proxy.looked = time.Time{}
	if got := app.clientIP(req("172.18.0.9")); got != "203.0.113.7" {
		t.Errorf("after the tunnel moved: client IP %s", got)
	}
	// Without PROXY_HOST: as before, the headers are believed.
	app.proxy = nil
	if got := app.clientIP(req("192.168.2.84")); got != "203.0.113.7" {
		t.Errorf("without PROXY_HOST: %s", got)
	}
}

func TestWaitBackground(t *testing.T) {
	_, app := newTestApp(t)
	var done atomic.Bool
	app.background(func() {
		time.Sleep(50 * time.Millisecond)
		done.Store(true)
	})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if !app.waitBackground(ctx) || !done.Load() {
		t.Error("waitBackground returned before the work ended")
	}
	block := make(chan struct{})
	app.background(func() { <-block })
	short, cancel2 := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel2()
	if app.waitBackground(short) {
		t.Error("waitBackground should give up when its context ends")
	}
	close(block)
}
