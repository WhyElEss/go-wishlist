package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Discogs' API Terms of Use (2025-05-27): no API content more than six hours
// older than discogs.com, and "Data provided by Discogs" next to the data,
// linked to the discogs.com page, without nofollow.
func TestDiscogsPriceAgesOut(t *testing.T) {
	recent := time.Now().Add(-5 * time.Hour)
	old := time.Now().Add(-7 * time.Hour)
	for _, c := range []struct {
		name string
		it   Item
		want string
	}{
		{"recent", Item{URL: "https://www.discogs.com/release/1", Price: "8.00", Currency: "USD", PriceCheckedAt: &recent}, "from $8.00"},
		{"older than 6 h", Item{URL: "https://www.discogs.com/release/1", Price: "8.00", Currency: "USD", PriceCheckedAt: &old}, ""},
		{"never read", Item{URL: "https://www.discogs.com/shop/item/2", Price: "9.00", Currency: "USD"}, ""},
		// Not an API link: a price typed in by hand is not Discogs API data.
		{"manual", Item{URL: "https://www.discogs.com/artist/3", Price: "7.00", Currency: "USD"}, "$7.00"},
		{"other shop", Item{URL: "https://shop.example/x", Price: "5", Currency: "CAD"}, "CA$5"},
	} {
		if got := itemPrice(&c.it, "en"); got != c.want {
			t.Errorf("%s: itemPrice = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestDiscogsNoOfferClearsPrice(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/1":
			w.Write([]byte(`{"title":"Baby","artists":[{"name":"Yello"}],"formats":[{"name":"Vinyl"}]}`))
		case "/marketplace/stats/1":
			w.Write([]byte(`{"num_for_sale":0,"lowest_price":null}`))
		case "/marketplace/listings/2":
			w.Write([]byte(`{"status":"Sold","price":{"value":20,"currency":"USD"},"release":{"artist":"Yello","title":"Flag"}}`))
		case "/releases/3":
			w.Write([]byte(`{"title":"Stella","artists":[{"name":"Yello"}]}`))
		case "/marketplace/stats/3":
			http.Error(w, "busy", http.StatusInternalServerError)
		default:
			http.NotFound(w, r)
		}
	}))
	defer api.Close()

	_, app := newTestApp(t)
	app.discogs.base = api.URL
	app.priceRefreshPause = 0
	app.store.update(func(d *Data) error {
		d.Items = []*Item{
			{ID: "rel", URL: "https://www.discogs.com/release/1-Yello-Baby", Title: "Baby", Price: "14.61", Currency: "USD", Quantity: 1, Status: statusActive},
			{ID: "sold", URL: "https://www.discogs.com/shop/item/2", Title: "Flag", Price: "20.00", Currency: "USD", Quantity: 1, Status: statusActive},
			{ID: "err", URL: "https://www.discogs.com/release/3", Title: "Stella", Price: "11.00", Currency: "USD", Quantity: 1, Status: statusActive},
		}
		return nil
	})
	app.refreshPrices(context.Background())
	app.store.view(func(d *Data) {
		for _, id := range []string{"rel", "sold"} {
			if it := d.item(id); it.Price != "" || it.PriceCheckedAt == nil {
				t.Errorf("%s: price %q, checked %v; want cleared and checked", id, it.Price, it.PriceCheckedAt)
			}
		}
		// A failed stats call is no proof of "no offer": price kept, not re-dated.
		if it := d.item("err"); it.Price != "11.00" || it.PriceCheckedAt != nil {
			t.Errorf("err: price %q, checked %v", it.Price, it.PriceCheckedAt)
		}
	})
}

func TestDiscogsCreditLink(t *testing.T) {
	srv, app := newTestApp(t)
	now := time.Now()
	const dg = "https://www.discogs.com/release/201415-Donna-Summer"
	app.store.update(func(d *Data) error {
		d.Items = []*Item{
			{ID: "dg", URL: dg, Title: "Donna", Price: "8.50", Currency: "USD", PriceCheckedAt: &now, Quantity: 1, Status: statusActive},
			{ID: "az", URL: "https://www.amazon.ca/dp/X", Title: "Kindle", Quantity: 1, Status: statusActive},
		}
		return nil
	})
	link := `<a class="data-credit" href="` + dg + `" target="_blank" rel="noopener">Data provided by Discogs</a>`
	get := func(path string) string {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		return body(t, resp)
	}
	// Owner decision 2026-12-01: no credit on the list cards; on the gift
	// pages it sits at the bottom of the closed condition block.
	inDetails := `<p class="hint">` + link + `</p>
  </details>`
	if page := get("/"); strings.Contains(page, "Data provided by Discogs") {
		t.Error("the list must not credit Discogs on the cards")
	}
	if page := get("/item/dg"); strings.Count(page, "Data provided by Discogs") != 1 || !strings.Contains(page, inDetails) {
		t.Error("the reserve step should credit Discogs once, at the end of the condition block")
	}
	if page := get("/item/az"); strings.Contains(page, "Data provided by Discogs") {
		t.Error("a non-Discogs gift credits Discogs")
	}
	if strings.Contains(link, "nofollow") {
		t.Error("the credit must not be nofollow")
	}
	// The reservation page credits it too.
	resp, err := http.PostForm(srv.URL+"/item/dg/reserve", nil)
	if err != nil {
		t.Fatal(err)
	}
	if page := body(t, resp); strings.Count(page, "Data provided by Discogs") != 1 || !strings.Contains(page, inDetails) {
		t.Error("the reservation page should credit Discogs once, at the end of the condition block")
	}
}
