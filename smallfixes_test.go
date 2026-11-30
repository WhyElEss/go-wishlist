package main

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Only the current version's ?v= is immutable for a year.
func TestStaticCacheOnlyForThisVersion(t *testing.T) {
	srv, _ := newTestApp(t)
	for q, want := range map[string]string{
		"?v=" + version: "public, max-age=31536000, immutable",
		"?v=old":        "public, max-age=86400",
		"":              "public, max-age=86400",
	} {
		resp, err := http.Get(srv.URL + "/static/style.css" + q)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if got := resp.Header.Get("Cache-Control"); got != want {
			t.Errorf("style.css%s: Cache-Control %q, want %q", q, got, want)
		}
	}
}

// A reminder that could not be sent is tried again, at most maxReminderTries times.
func TestReminderRetriedAfterFailure(t *testing.T) {
	_, app := newTestApp(t)
	app.cfg.BaseURL = "https://wishlist.example"
	app.mail = &mailer{host: "127.0.0.1", port: "1", from: "Wishlist <w@example.com>"} // nothing listens: every send fails
	now := time.Now()
	app.store.update(func(d *Data) error {
		d.Items = []*Item{{ID: "i", Title: "Kettle", Quantity: 1, Status: statusActive, Reservations: []*Reservation{
			{Token: "tok", Email: "guest@example.com", CreatedAt: now.Add(-12 * 24 * time.Hour), ExpiresAt: now.Add(2 * 24 * time.Hour)},
		}}}
		return nil
	})
	state := func() (bool, int) {
		var sent bool
		var tries int
		app.store.view(func(d *Data) { r := d.Items[0].Reservations[0]; sent, tries = r.ReminderSent, r.ReminderTries })
		return sent, tries
	}
	for i := 1; i <= maxReminderTries+1; i++ {
		app.sweep(time.Now())
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		app.waitBackground(ctx)
		cancel()
		sent, tries := state()
		want := min(i, maxReminderTries)
		if sent || tries != want {
			t.Fatalf("sweep %d: sent %v tries %d, want not sent and %d tries", i, sent, tries, want)
		}
	}
}

// A mistyped email does not use up the guest's reservation attempts.
func TestBadEmailDoesNotUseTheLimit(t *testing.T) {
	srv, app := newTestApp(t)
	app.cfg.BaseURL = srv.URL
	app.mail = &mailer{host: "127.0.0.1", port: "1", from: "Wishlist <w@example.com>"}
	app.store.update(func(d *Data) error {
		d.Items = []*Item{{ID: "i", Title: "Kettle", Quantity: 1, Status: statusActive}}
		return nil
	})
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for i := 0; i < 8; i++ {
		resp, _ := noRedirect.PostForm(srv.URL+"/item/i/reserve", url.Values{"email": {"not an email"}})
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("bad email %d: %d", i, resp.StatusCode)
		}
	}
	resp, _ := noRedirect.PostForm(srv.URL+"/item/i/reserve", url.Values{"email": {"guest@example.com"}})
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Errorf("good email after typos: %d, want 303", resp.StatusCode)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	app.waitBackground(ctx)
}

func TestWriteFileAtomic(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "x.json")
	for _, v := range []string{"one", "two"} {
		if err := writeFileAtomic(p, []byte(v), 0o600); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(p); string(b) != v {
			t.Errorf("content %q, want %q", b, v)
		}
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode().Perm())
	}
	if _, err := os.Stat(p + ".tmp"); !os.IsNotExist(err) {
		t.Error("temporary file left behind")
	}
}

// A picture missing when the list is drawn is measured again later.
func TestImageSizeNotCachedWhileMissing(t *testing.T) {
	_, app := newTestApp(t)
	if w, h := app.imageSize("g-later.png"); w != 0 || h != 0 {
		t.Fatalf("missing picture: %dx%d", w, h)
	}
	var buf bytes.Buffer
	png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 30, 20)))
	os.WriteFile(filepath.Join(app.imagesDir, "g-later.png"), buf.Bytes(), 0o644)
	if w, h := app.imageSize("g-later.png"); w != 30 || h != 20 {
		t.Errorf("after it appeared: %dx%d, want 30x20", w, h)
	}
}

// The settings page shows only the app's own mail-test error, never text
// taken from the URL.
func TestMailErrorNotFromURL(t *testing.T) {
	srv, app := newTestApp(t)
	app.cfg.BaseURL = srv.URL
	app.mail = &mailer{host: "127.0.0.1", port: "1", from: "Wishlist <w@example.com>"}
	cookie := &http.Cookie{Name: adminCookie, Value: app.signSession(time.Now().Add(time.Hour))}
	get := func(q string) string {
		req, _ := http.NewRequest(http.MethodGet, srv.URL+"/admin/settings"+q, nil)
		req.AddCookie(cookie)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return body(t, resp)
	}
	if page := get("?mailerr=Your+account+is+locked%2C+call+555"); strings.Contains(page, "call 555") {
		t.Error("text from ?mailerr= is shown")
	}
	if page := get("?mailok=attacker@example.com"); strings.Contains(page, "attacker@example.com") {
		t.Error("an address from ?mailok= is shown")
	}
	form := url.Values{"to": {"me@example.com"}}
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/admin/settings/mail-test", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(cookie)
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := noRedirect.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if loc := resp.Header.Get("Location"); loc != "/admin/settings?mailerr=smtp" {
		t.Fatalf("failed test mail redirects to %q", loc)
	}
	if page := get("?mailerr=smtp"); !strings.Contains(page, "connect") && !strings.Contains(page, "refused") {
		t.Error("the real SMTP error is not shown")
	}
}

func TestRatesReadTwiceADay(t *testing.T) {
	var calls int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.Write([]byte(`{"observations":[{"d":"2026-11-27","FXUSDCAD":{"v":"1.4247"}}]}`))
	}))
	defer api.Close()
	_, app := newTestApp(t)
	app.ratesBase = api.URL
	app.store.update(func(d *Data) error {
		d.Items = []*Item{{ID: "u", Price: "10", Currency: "USD"}}
		return nil
	})
	app.refreshRatesDue(context.Background())
	app.refreshRatesDue(context.Background())
	if calls != 1 {
		t.Errorf("two checks within %s read the rates %d times, want 1", ratesEvery, calls)
	}
	app.ratesRead = time.Now().Add(-ratesEvery)
	app.refreshRatesDue(context.Background())
	if calls != 2 {
		t.Errorf("after %s: %d reads, want 2", ratesEvery, calls)
	}
}

func TestAccessibilityDetails(t *testing.T) {
	css, _ := assets.ReadFile("static/style.css")
	if !strings.Contains(string(css), ".badge.private { background: var(--private); color: #1f1d1a; }") {
		t.Error("the Private badge text is not the dark colour (contrast)")
	}
	if !strings.Contains(string(css), "clip-path: inset(50%)") {
		t.Error(".sr-only is incomplete")
	}
	srv, app := newTestApp(t)
	cookie := &http.Cookie{Name: adminCookie, Value: app.signSession(time.Now().Add(time.Hour))}
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/admin", nil)
	req.Header.Set("Accept-Language", "en")
	req.AddCookie(cookie)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	page := body(t, resp)
	if !strings.Contains(page, `<th><span class="sr-only">Picture</span></th>`) {
		t.Error("the picture column has no header text")
	}
	if !strings.Contains(page, `id="order-status" role="status" data-moved="%s: “%s”, position %d"`) {
		t.Error("no status line for keyboard moves")
	}
	js, _ := assets.ReadFile("static/app.js")
	if !strings.Contains(string(js), "announce(row)") {
		t.Error("app.js does not announce keyboard moves")
	}
}
