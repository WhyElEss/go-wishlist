package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestFetchRetriesOnce(t *testing.T) {
	retryWait, maxRetryWait = 0, time.Second
	t.Cleanup(func() { retryWait, maxRetryWait = 5*time.Second, 30*time.Second })

	var hits = map[string]*int32{"/busy": new(int32), "/down": new(int32), "/denied": new(int32)}
	shop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(hits[r.URL.Path], 1)
		switch r.URL.Path {
		case "/busy": // 429 once, then the page
			if n == 1 {
				w.Header().Set("Retry-After", "0")
				http.Error(w, "slow down", http.StatusTooManyRequests)
				return
			}
			w.Write([]byte(`<meta property="og:title" content="Flag">`))
		case "/down":
			http.Error(w, "down", http.StatusServiceUnavailable)
		case "/denied":
			http.Error(w, "no", http.StatusForbidden)
		}
	}))
	defer shop.Close()

	page, _, err := fetchPage(context.Background(), shop.Client(), shop.URL+"/busy", browserUA)
	if err != nil || !strings.Contains(page, "Flag") || *hits["/busy"] != 2 {
		t.Errorf("429 then 200: page %q, err %v, %d requests", page, err, *hits["/busy"])
	}
	if _, _, err := fetchPage(context.Background(), shop.Client(), shop.URL+"/down", browserUA); err == nil || *hits["/down"] != 2 {
		t.Errorf("503 twice: err %v, %d requests (want an error after 2)", err, *hits["/down"])
	}
	if _, _, err := fetchPage(context.Background(), shop.Client(), shop.URL+"/denied", browserUA); err == nil || *hits["/denied"] != 1 {
		t.Errorf("403: err %v, %d requests (want no repeat)", err, *hits["/denied"])
	}

	for _, c := range []struct {
		status int
		after  string
		want   time.Duration
	}{
		{429, "", 0}, {503, "1", time.Second}, {503, "3600", time.Second}, {404, "", -1}, {403, "1", -1}, {500, "soon", 0},
	} {
		if got := retryDelay(c.status, c.after); got != c.want {
			t.Errorf("retryDelay(%d, %q) = %v, want %v", c.status, c.after, got, c.want)
		}
	}
}

func TestCurlRetriesOnce(t *testing.T) {
	if curlPath == "" {
		t.Skip("no curl")
	}
	retryWait = 0
	t.Cleanup(func() { retryWait = 5 * time.Second })
	var n int32
	shop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&n, 1) == 1 {
			w.Header().Set("Retry-After", "0")
			http.Error(w, "slow down", http.StatusTooManyRequests)
			return
		}
		w.Write([]byte(`<span id="productTitle">Seal</span>`))
	}))
	defer shop.Close()
	page, final, err := curlPage(context.Background(), shop.URL+"/dp/S", browserUA)
	if err != nil || page != `<span id="productTitle">Seal</span>` || final.Path != "/dp/S" || n != 2 {
		t.Errorf("curl 429 then 200: %q %v %v, %d requests", page, final, err, n)
	}
}

// An Amazon answer that is not a product page is a failed read, not a page
// "without a price": a refresh then keeps Unavailable as it was.
func TestAmazonStubPageIsAnError(t *testing.T) {
	stub := `<html><head><title>Amazon.ca</title></head><body>Click the button below to continue shopping</body></html>`
	err := amazonProductPage(stub)
	if err == nil || !strings.Contains(err.Error(), `not a product page (title "Amazon.ca"`) {
		t.Errorf("stub page: %v", err)
	}
	if err := amazonProductPage(`<span id="productTitle"> Technique </span><div id="unqualifiedBuyBox">`); err != nil {
		t.Errorf("unavailable product page refused: %v", err)
	}

	shop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(stub))
	}))
	defer shop.Close()
	az := newAmazonUS(shop.URL, func() string { return "10001" })
	if _, err := az.fetchMeta(context.Background(), shop.URL+"/dp/X"); err == nil {
		t.Error("amazon.com reader took a stub page for a product page")
	}
}
