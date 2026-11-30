package main

import (
	"errors"
	"log"
	"net/http"
	"net/mail"
	"net/url"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	mineCookie = "wl_mine"
	maxMine    = 20
)

type cardView struct {
	ID, URL, Title, Image, PriceText, Site, Notes string
	Priority                                      int
	Quantity, Left                                int
	Available, Unavailable                        bool
	// Private: shown only to the signed-in owner, framed green, links to the shop.
	Private bool
	// Got: received or already owned; shown only to the signed-in owner, grey,
	// at the very end, not a link.
	Got bool

	// Discogs gifts: Mint/NM only; Grading holds the definitions.
	Discogs bool
	// Credit: the data comes from the Discogs API, so "Data provided by
	// Discogs" links to the gift's discogs.com page (API terms).
	Credit    bool
	Grading   grading
	MineToken string

	// ImgW, ImgH: the picture's pixel size for the list's img tag (0 =
	// unknown), so cards keep their layout while pictures load.
	ImgW, ImgH int
}

func makeCard(it *Item, now time.Time, lang string) cardView {
	c := cardView{
		ID:        it.ID,
		URL:       it.URL,
		Title:     it.Title,
		Image:     it.Image,
		PriceText: itemPrice(it, lang),
		Site:      siteName(it.URL),
		Notes:     it.Notes,
		Priority:  it.Priority,
		Quantity:  it.Quantity,
		Left:      it.left(now),
		Available: it.available(now),

		Unavailable: it.Unavailable,
		Private:     it.Status == statusPrivate,
		Got:         it.got(),
	}
	if u, err := url.Parse(it.URL); err == nil && isDiscogs(u) {
		c.Discogs, c.Grading = true, gradingFor(lang, it.Format)
		c.Credit = fromDiscogsAPI(it.URL)
	}
	return c
}

// mineTokens reads the reservation tokens this browser holds.
func mineTokens(r *http.Request) []string {
	c, err := r.Cookie(mineCookie)
	if err != nil || c.Value == "" {
		return nil
	}
	return strings.Split(c.Value, ".")
}

func (a *App) setMine(w http.ResponseWriter, r *http.Request, tokens []string) {
	if len(tokens) > maxMine {
		tokens = tokens[len(tokens)-maxMine:]
	}
	c := &http.Cookie{
		Name:     mineCookie,
		Value:    strings.Join(tokens, "."),
		Path:     "/",
		MaxAge:   365 * 24 * 3600,
		HttpOnly: true,
		Secure:   isHTTPS(r),
		SameSite: http.SameSiteLaxMode,
	}
	if len(tokens) == 0 {
		c.MaxAge = -1
	}
	http.SetCookie(w, c)
}

func (a *App) addMine(w http.ResponseWriter, r *http.Request, token string) {
	tokens := mineTokens(r)
	for _, t := range tokens {
		if t == token {
			return
		}
	}
	a.setMine(w, r, append(tokens, token))
}

func (a *App) dropMine(w http.ResponseWriter, r *http.Request, token string) {
	var kept []string
	for _, t := range mineTokens(r) {
		if t != token {
			kept = append(kept, t)
		}
	}
	a.setMine(w, r, kept)
}

type indexPage struct {
	base
	Intro string
	Cards []cardView
}

func (a *App) handleIndex(w http.ResponseWriter, r *http.Request) {
	lang := detectLang(r)
	mine := map[string]bool{}
	for _, t := range mineTokens(r) {
		mine[t] = true
	}
	now := time.Now()
	owner := a.isAdmin(r)
	var cards []cardView
	var intro string
	a.store.view(func(d *Data) {
		intro = d.Settings.intro(lang)
		for _, it := range sortedItems(d.Items, d.Settings.SortOrder, d.Rates) {
			if it.Status != statusActive && !(owner && (it.Status == statusPrivate || it.got())) {
				continue
			}
			c := makeCard(it, now, lang)
			for _, res := range it.Reservations {
				if res.live(now) && mine[res.Token] {
					c.MineToken = res.Token
				}
			}
			cards = append(cards, c)
		}
	})
	// Gifts that can still be taken first, then reserved ones; after them
	// the owner's private gifts, and the owner's gifts already received or
	// owned at the very end. Within each group "really want" (★) above the
	// rest, then the order chosen in the admin panel.
	rank := func(c cardView) int {
		switch {
		case c.Got:
			return 3
		case c.Private:
			return 2
		case c.Available:
			return 0
		}
		return 1
	}
	sort.SliceStable(cards, func(i, j int) bool {
		if ri, rj := rank(cards[i]), rank(cards[j]); ri != rj {
			return ri < rj
		}
		return cards[i].Priority > cards[j].Priority
	})
	for i := range cards {
		cards[i].ImgW, cards[i].ImgH = a.imageSize(cards[i].Image)
	}
	p := indexPage{base: a.base(r, lang, ""), Intro: intro, Cards: cards}
	// One address for the list: "/?m=cancelled" is the same page.
	p.Canonical = a.origin(r) + "/"
	if r.URL.Query().Get("m") == "cancelled" {
		p.Flash = tr(lang, "cancelled")
	}
	a.render(w, http.StatusOK, "index", p)
}

func (a *App) handleLang(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	if code != "ru" && code != "en" {
		http.NotFound(w, r)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: "lang", Value: code, Path: "/", MaxAge: 365 * 24 * 3600, SameSite: http.SameSiteLaxMode, Secure: isHTTPS(r)})
	next := r.URL.Query().Get("next")
	if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.Contains(next, `\`) {
		next = "/"
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
}

var reImageName = regexp.MustCompile(`^[A-Za-z0-9_-]+\.(jpg|png|webp|gif|avif)$`)

func (a *App) handleImage(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !reImageName.MatchString(name) {
		http.NotFound(w, r)
		return
	}
	// File names are unique per download, so they can be cached for good.
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeFile(w, r, filepath.Join(a.imagesDir, name))
}

type reservePage struct {
	base
	Card         cardView
	Days         int
	EmailEnabled bool
}

func (a *App) handleReserveForm(w http.ResponseWriter, r *http.Request) {
	lang := detectLang(r)
	now := time.Now()
	var card cardView
	var found bool
	var days int
	a.store.view(func(d *Data) {
		days = d.Settings.ReserveDays
		if it := d.item(r.PathValue("id")); it != nil && it.Status == statusActive {
			card, found = makeCard(it, now, lang), true
		}
	})
	if !found {
		a.renderMessage(w, r, http.StatusNotFound, tr(lang, "item_not_found"))
		return
	}
	if !card.Available {
		a.renderMessage(w, r, http.StatusConflict, tr(lang, "unavailable"))
		return
	}
	b := a.base(r, lang, card.Title)
	b.Canonical = a.origin(r) + "/item/" + card.ID
	b.Description = card.Title + " — " + card.Site
	a.render(w, http.StatusOK, "reserve", reservePage{
		base:         b,
		Card:         card,
		Days:         days,
		EmailEnabled: a.mail.enabled(),
	})
}

func (a *App) handleReserve(w http.ResponseWriter, r *http.Request) {
	lang := detectLang(r)
	var email string
	// With mail configured the email is required: the reservation link only
	// reaches the guest by mail.
	if a.mail.enabled() {
		e := strings.TrimSpace(r.FormValue("email"))
		if e == "" {
			a.renderMessage(w, r, http.StatusBadRequest, tr(lang, "email_required"))
			return
		}
		addr, err := mail.ParseAddress(e)
		if err != nil || len(addr.Address) > 254 {
			a.renderMessage(w, r, http.StatusBadRequest, tr(lang, "bad_email"))
			return
		}
		email = addr.Address
	}
	// Counted after the email check: a mistyped address must not use up
	// the guest's attempts.
	if !a.reserveLimit.allow(a.clientIP(r)) {
		a.renderMessage(w, r, http.StatusTooManyRequests, tr(lang, "rate_limited"))
		return
	}

	now := time.Now()
	token := newToken()
	var title string
	var expires time.Time
	err := a.store.update(func(d *Data) error {
		it := d.item(r.PathValue("id"))
		if it == nil || it.Status != statusActive {
			return errNotFound
		}
		if !it.available(now) {
			return errUnavailable
		}
		expires = now.AddDate(0, 0, d.Settings.ReserveDays)
		it.Reservations = append(it.Reservations, &Reservation{
			ID: newID(), Token: token, Email: email, Lang: lang,
			CreatedAt: now, ExpiresAt: expires, LinkEmailed: email != "",
		})
		title = it.Title
		return nil
	})
	switch {
	case errors.Is(err, errNotFound):
		a.renderMessage(w, r, http.StatusNotFound, tr(lang, "item_not_found"))
		return
	case errors.Is(err, errUnavailable):
		a.renderMessage(w, r, http.StatusConflict, tr(lang, "unavailable"))
		return
	case err != nil:
		log.Printf("reserve: %v", err)
		a.renderMessage(w, r, http.StatusInternalServerError, tr(lang, "server_error"))
		return
	}

	a.addMine(w, r, token)
	a.notify("reserved", title)
	if email != "" {
		a.background(func() { a.sendConfirmation(email, lang, token, title, expires) })
	}
	http.Redirect(w, r, "/r/"+token, http.StatusSeeOther)
}

type regionView struct {
	Code    string
	Fields  []addrField // filled fields only
	CopyAll string
	Active  bool
}

type reservationPage struct {
	base
	Card      cardView
	Token     string
	ExpiresAt time.Time
	SelfURL   string
	Purchased bool
	Emailed   bool

	Regions []regionView

	// FixedRegion: the item allows a single address, so there is no switch.
	FixedRegion bool
}

func (a *App) handleReservation(w http.ResponseWriter, r *http.Request) {
	lang := detectLang(r)
	token := r.PathValue("token")
	now := time.Now()
	var p reservationPage
	var found bool
	var itemRegion string
	var settings Settings
	a.store.view(func(d *Data) {
		it, res := d.findReservation(token)
		if it == nil || !res.live(now) {
			return
		}
		found = true
		settings = d.Settings
		p.Card = makeCard(it, now, lang)
		p.ExpiresAt = res.ExpiresAt
		p.Purchased = res.PurchasedAt != nil
		p.Emailed = res.LinkEmailed || res.Email != "" // Email alone: reservations made before LinkEmailed existed
		itemRegion = it.Region
	})
	if !found {
		a.renderMessage(w, r, http.StatusNotFound, tr(lang, "not_found"))
		return
	}
	// A region set on the item is the only address offered: shipping across
	// the border means duties and international postage. "Auto" offers both,
	// starting from the visitor's country.
	codes := []string{"US", "CA"}
	if itemRegion != "" {
		codes = []string{itemRegion}
		p.FixedRegion = true
	} else {
		itemRegion = a.visitorRegion(r)
	}
	for _, code := range codes {
		addr := settings.address(code)
		rv := regionView{Code: code, Active: code == itemRegion}
		if !addr.empty() {
			for _, f := range addr.fields() {
				if f.Value != "" {
					rv.Fields = append(rv.Fields, f)
				}
			}
			rv.CopyAll = addr.text()
		}
		p.Regions = append(p.Regions, rv)
	}
	p.base = a.base(r, lang, tr(lang, "res_title"))
	p.Token = token
	p.SelfURL = a.origin(r) + "/r/" + token
	if r.URL.Query().Get("m") == "purchased" {
		p.Flash = tr(lang, "purchased_done")
	}
	a.addMine(w, r, token)
	a.render(w, http.StatusOK, "reservation", p)
}

func (a *App) handlePurchased(w http.ResponseWriter, r *http.Request) {
	lang := detectLang(r)
	token := r.PathValue("token")
	now := time.Now()
	var title string
	var first bool
	err := a.store.update(func(d *Data) error {
		it, res := d.findReservation(token)
		if it == nil || !res.live(now) {
			return errNotFound
		}
		if res.PurchasedAt != nil {
			return errNoChange
		}
		res.PurchasedAt = &now
		res.Email = ""
		title, first = it.Title, true
		return nil
	})
	if errors.Is(err, errNotFound) {
		a.renderMessage(w, r, http.StatusNotFound, tr(lang, "not_found"))
		return
	}
	if err != nil {
		log.Printf("purchased: %v", err)
		a.renderMessage(w, r, http.StatusInternalServerError, tr(lang, "server_error"))
		return
	}
	if first {
		a.notify("purchased", title)
	}
	http.Redirect(w, r, "/r/"+token+"?m=purchased", http.StatusSeeOther)
}

func (a *App) handleCancel(w http.ResponseWriter, r *http.Request) {
	lang := detectLang(r)
	token := r.PathValue("token")
	var title string
	err := a.store.update(func(d *Data) error {
		it, res := d.findReservation(token)
		if it == nil {
			return errNotFound
		}
		// A gift marked as bought stays taken: cancelling then would offer
		// it to other guests although it is already on its way. The owner
		// can still release it in the admin panel.
		if res.PurchasedAt != nil {
			return errBought
		}
		kept := it.Reservations[:0]
		for _, x := range it.Reservations {
			if x != res {
				kept = append(kept, x)
			}
		}
		it.Reservations = kept
		title = it.Title
		return nil
	})
	if errors.Is(err, errNotFound) {
		a.dropMine(w, r, token)
		a.renderMessage(w, r, http.StatusNotFound, tr(lang, "not_found"))
		return
	}
	if errors.Is(err, errBought) {
		a.renderMessage(w, r, http.StatusConflict, tr(lang, "cancel_bought"))
		return
	}
	if err != nil {
		log.Printf("cancel: %v", err)
		a.renderMessage(w, r, http.StatusInternalServerError, tr(lang, "server_error"))
		return
	}
	a.dropMine(w, r, token)
	a.notify("cancelled", title)
	http.Redirect(w, r, "/?m=cancelled", http.StatusSeeOther)
}
