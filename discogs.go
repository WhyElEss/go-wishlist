package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Discogs pages sit behind a Cloudflare JavaScript challenge (HTTP 403 "Just
// a moment..." for any plain client); master, release and marketplace
// listing links are read from the API at api.discogs.com instead. Since
// 2026-12-01 the API answers any request without credentials with HTTP 401
// "You must authenticate to access this resource." (measured from the Pi;
// the API docs now say "All API requests now require authentication."), so
// a personal access token (DISCOGS_TOKEN) is sent as
// "Authorization: Discogs token=…", one of the forms the docs give. A header
// keeps the token out of URLs and error texts.
type discogsAPI struct {
	base   string // https://api.discogs.com; a test server in tests
	client *http.Client
	token  string
}

// The API asks for a User-Agent that names the application.
const discogsUA = "WishlistBot/1.0 +https://github.com/WhyElEss/go-wishlist"

func isDiscogs(u *url.URL) bool {
	if u == nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "discogs.com" || host == "www.discogs.com"
}

// /master/239695-Various-..., /release/201415-..., /sell/release/21433207
// (all offers for a release, read as the release), /shop/item/3170084632 or
// /sell/item/3170084632 (a single listing), optionally after a language
// prefix such as /fr/.
var reDiscogsPath = regexp.MustCompile(`^/(?:[a-z]{2}(?:-[a-z]{2})?/)?(master|release|sell/release|shop/item|sell/item)/(\d+)(?:[-/]|$)`)

// discogsRef returns kind "master", "release" or "listing" and the ID.
func discogsRef(u *url.URL) (kind, id string, ok bool) {
	m := reDiscogsPath.FindStringSubmatch(strings.ToLower(u.Path))
	if m == nil {
		return "", "", false
	}
	switch m[1] {
	case "shop/item", "sell/item":
		return "listing", m[2], true
	case "sell/release":
		return "release", m[2], true
	}
	return m[1], m[2], true
}

// fetchListing reads one seller's offer: a fixed price in USD.
func (d *discogsAPI) fetchListing(ctx context.Context, u *url.URL, id string) (Meta, error) {
	var l struct {
		Status string `json:"status"`
		Price  struct {
			Value    float64 `json:"value"`
			Currency string  `json:"currency"`
		} `json:"price"`
		Release struct {
			Artist string `json:"artist"`
			Title  string `json:"title"`
			Format string `json:"format"`
			Images []struct {
				Type string `json:"type"`
				URI  string `json:"uri"`
			} `json:"images"`
		} `json:"release"`
	}
	if err := d.get(ctx, "/marketplace/listings/"+id+"?curr_abbr=USD", &l); err != nil {
		return Meta{}, err
	}
	it := discogsItem{Title: l.Release.Title, Images: l.Release.Images}
	if l.Release.Artist != "" {
		it.Artists = append(it.Artists, struct {
			Name string `json:"name"`
		}{l.Release.Artist})
	}
	m := Meta{Title: it.name(), Image: it.image(), FinalURL: u, Format: formatFromDescription(l.Release.Format)}
	// A sold or withdrawn listing has no price any more: showing the last
	// one would be Discogs data older than the API terms allow.
	if l.Status == "For Sale" && l.Price.Value > 0 {
		m.Price, m.Currency = formatAmount(l.Price.Value), l.Price.Currency
	} else {
		m.NoOffer = true
	}
	return m, nil
}

func (d *discogsAPI) get(ctx context.Context, path string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, d.base+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", discogsUA)
	req.Header.Set("Accept", "application/json")
	if d.token != "" {
		req.Header.Set("Authorization", "Discogs token="+d.token)
	}
	resp, err := doRetry(d.client, req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Discogs API: HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, maxPageBytes)).Decode(v)
}

type discogsItem struct {
	Title   string `json:"title"`
	Artists []struct {
		Name string `json:"name"`
	} `json:"artists"`
	Images []struct {
		Type string `json:"type"`
		URI  string `json:"uri"`
	} `json:"images"`
	LowestPrice *float64 `json:"lowest_price"`
	Formats     []struct {
		Name string `json:"name"`
	} `json:"formats"`
	MainRelease int `json:"main_release"`
}

func (it discogsItem) format() string {
	var names []string
	for _, f := range it.Formats {
		names = append(names, f.Name)
	}
	return formatFromNames(names)
}

// Discogs tells same-named artists apart with " (2)" and similar.
var reDiscogsArtistNo = regexp.MustCompile(`\s*\(\d+\)$`)

func (it discogsItem) name() string {
	var names []string
	for _, a := range it.Artists {
		names = append(names, reDiscogsArtistNo.ReplaceAllString(a.Name, ""))
	}
	if len(names) == 0 {
		return it.Title
	}
	return strings.Join(names, ", ") + " – " + it.Title
}

func (it discogsItem) image() string {
	for _, im := range it.Images {
		if im.Type == "primary" && im.URI != "" {
			return im.URI
		}
	}
	if len(it.Images) > 0 {
		return it.Images[0].URI
	}
	return ""
}

func formatAmount(v float64) string { return strconv.FormatFloat(v, 'f', 2, 64) }

// fetchMeta reads a master or release. The price is the lowest offer on the
// Discogs marketplace in USD (sellers worldwide, shipping not included).
func (d *discogsAPI) fetchMeta(ctx context.Context, u *url.URL) (Meta, error) {
	kind, id, ok := discogsRef(u)
	if !ok {
		return Meta{}, errors.New("Discogs: only master, release and listing links can be read")
	}
	if kind == "listing" {
		return d.fetchListing(ctx, u, id)
	}
	var it discogsItem
	if err := d.get(ctx, "/"+kind+"s/"+id, &it); err != nil {
		return Meta{}, err
	}
	m := Meta{Title: it.name(), Image: it.image(), FinalURL: u, Format: it.format()}
	if kind == "master" && it.MainRelease > 0 {
		// Masters carry no format; the main release has one.
		var main discogsItem
		if err := d.get(ctx, "/releases/"+strconv.Itoa(it.MainRelease), &main); err == nil {
			m.Format = main.format()
		}
	}

	switch kind {
	case "release":
		// The stats call names its currency in the answer; the release's own
		// lowest_price ignores curr_abbr without a signed-in user (measured).
		var st struct {
			LowestPrice *struct {
				Value    float64 `json:"value"`
				Currency string  `json:"currency"`
			} `json:"lowest_price"`
		}
		// A failed stats call says nothing about offers: the price is left
		// unread (and the stored one ages out, see discogsMaxAge).
		if err := d.get(ctx, "/marketplace/stats/"+id+"?curr_abbr=USD", &st); err == nil {
			if st.LowestPrice != nil && st.LowestPrice.Value > 0 {
				m.Price, m.Currency = formatAmount(st.LowestPrice.Value), st.LowestPrice.Currency
			} else {
				m.NoOffer = true
			}
		}
	case "master":
		// Masters have no stats call. Their lowest_price matched the USD
		// stats of the same release when measured (8.0 = 8.0 USD), so it is
		// taken as USD.
		if it.LowestPrice != nil && *it.LowestPrice > 0 {
			m.Price, m.Currency = formatAmount(*it.LowestPrice), "USD"
		} else {
			m.NoOffer = true
		}
	}
	return m, nil
}
