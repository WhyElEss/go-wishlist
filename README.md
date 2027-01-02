# go-wishlist

A self-hosted gift wishlist with anonymous reservations. One Go binary built only on the standard library, all state in one JSON file, runs in Docker on a Raspberry Pi behind a Cloudflare Tunnel.

The owner adds links to any online shop; guests see cards with a picture, price and store, pick a gift without signing up, and the card turns grey for everyone else. After reserving, the guest gets the shipping address to use and a private link to mark the gift as bought or cancel the reservation (until it is marked as bought).

The site and the admin panel are in Russian and English (picked from the browser, with a switch); Russian counts use the Unicode CLDR plural forms (1 день, 2 дня, 5 дней).

## Features

**For guests**

- A tap anywhere on a card opens the next step; shop links appear only after that.
- Anonymous reservation: no name or account. The reservation lasts N days (14 by default) unless marked as bought.
- After reserving: the shipping address as copyable fields (tap a field to copy it, or **Copy All**), the store link, **I bought it** and **Cancel**. Once a gift is marked as bought it can no longer be cancelled (it is already on its way); the owner can still release it in the admin panel.
- Discogs gifts may only be bought in Mint or Near Mint (both Media and Sleeve Condition). The card says so, and the reserve step and reservation page show the rule with Discogs' own grade definitions for the release's format (vinyl, CD or cassette) in a block that stays collapsed until the guest opens it; Russian visitors get a translation.
- Data read from the Discogs API carries **Data provided by Discogs**, a link to the gift's page on discogs.com: at the end of the collapsed condition block on the reserve step and reservation page, and in the admin list (not on the list cards). Their terms also forbid showing API data more than six hours behind discogs.com: a Discogs price not read in the last six hours is not shown, and a price disappears as soon as the API says nothing is for sale.
- **How to give the gift**, shown before reserving, has two parts: hand it over in person (order to your own address), or order it to the owner's address (a US store ships to the US address, a store in any other country to the Canadian one). Below them, in bold: ordering to your own address is always possible, even when the gift is tied to a store in one country. For such a gift the next step shows only that one of the owner's addresses.
- Email is required to reserve (the reserve button stays disabled until a valid address is entered): the guest gets the link to the reservation right away and one reminder 3 days before it expires. The reservation page shows the link to copy only when it was not emailed (mail turned off, or a reservation from before email was required).
- The browser remembers its own reservations (cookie), so the card says "You're gifting this".

**For the owner (admin panel)**

- Add a gift by pasting a link; title, picture and price are read from the page.
- The gift list in the admin panel has four parts: ★ **Really want** on top, everything else, **Private**, and **Already have or received** at the bottom. On the site the same order holds, ★ gifts get a red frame, and reserved gifts go to the end.
- Order of the list: manual, or sorted by date added, title (Latin titles first, then Cyrillic) or price, each ascending or descending. Prices in other currencies are compared in Canadian dollars at the Bank of Canada daily average rate (Valet API, read at start and then every 12 hours, before a price check); gifts without a price or temporarily unavailable go last.
- Rows can always be dragged (mouse, touch or arrow keys). A drag switches the list to manual order, keeping the current order plus the change; moving a row into the top part sets ★, into Private sets the status private, into the bottom part sets the status "already have", and moving it out of one of them clears that (out of Private or the bottom part the gift becomes active again).
- Per-gift quantity, notes, status (active / private / received / already have) and shipping region (auto / US only / Canada only). The status can be changed right in the list from a menu next to each gift (saved at once).
- **Private** gifts are hidden from guests. The owner, while signed in to the admin panel in the same browser, sees them on the site after the available and reserved gifts (before the ones already received) with a green frame and a "Private" label; tapping one opens the shop. Their prices are checked every hour like active gifts.
- Gifts **received** or **already have** are hidden from guests too. The signed-in owner sees them on the site after all other gifts, greyed out, labelled "Already got it", and not clickable.
- The admin panel shows how many units of each gift are reserved and bought, and the owner's notices name the gift.
- Prices are re-read every hour on the hour (container time zone), and one minute after start when the last check is more than an hour old. A check takes a few seconds per gift (requests are spaced 5 seconds apart). A price is only replaced by a price actually read from the shop; manual prices for shops that cannot be read stay as they are. A request that gets HTTP 429 (too many requests) or 5xx, or fails to connect, is tried once more after 5 seconds or the shop's `Retry-After` (at most 30). The container log names a gift the check could not read and why (HTTP status, timeout, not a product page, or no price on the page) when that starts or the reason changes, and says when it is read again; a shop that keeps refusing is not repeated every hour (it is logged once more after a restart).
- When a shop says an item is out of stock, guests see "Temporarily unavailable in store" instead of a price until the hourly check finds it in stock again. Some shops keep showing a price for items they cannot sell (sony.ca); the price is still stored, just hidden.
- Email notices to the owner about reservations, purchases, cancellations and expiries, in Russian or English (a setting; Russian by default).
- Shipping addresses for the US and Canada are edited in the settings as separate fields (name, two address lines, city, province or state, postal code, country). They are stored in the data volume, not in the repository.

**Site**

- Two buttons in the header on every page, admin panel included: the other language (RU / EN; a cookie, else the browser's language) and the theme, which cycles auto → light → dark. Auto follows the system; a chosen theme is kept in the browser's `localStorage` and applied in `<head>` before the page is drawn.
- Open to search engines and link-preview crawlers: `robots.txt` allows the gift list and the gift pages and closes `/admin`, `/r/` (reservation pages, which hold the shipping address) and `/lang/`; those pages also answer with `noindex`. There is no sitemap: the list is the one page worth finding, and gift pages come and go. The list and each gift page name their one address with `<link rel="canonical">` (also `og:url`), so `/?m=cancelled` and the like are not indexed as pages of their own. With `BASE_URL` set, any other host name (a standby's own hostname, the LAN address) answers with `X-Robots-Tag: noindex`, so a second copy is never indexed as a second site.
- Pictures are shrunk when they are downloaded: at most 640 pixels on the longest side (a list card is about 300 CSS pixels wide, doubled for Retina screens), re-encoded as JPEG quality 75 on a white background, and kept as downloaded when that would not be smaller. WebP and AVIF, which Go's standard library cannot decode, are asked for again as JPEG or PNG, which many shop CDNs send on request. Pictures stored by older versions are shrunk once at start-up. On the 27 pictures of the live list this took them from 3.6 MB to 1.2 MB.
- Card pictures carry their width and height, so the layout does not jump while they load; the first four are loaded at once (the first with high priority), the rest lazily.
- Files under `/static/` linked with the running version (`?v=<commit>`) are cached for a year, any other `?v=` or none for a day, pictures for good (each download gets a new file name). HTTPS responses carry `Strict-Transport-Security` (one year, this host only); every response carries `Cross-Origin-Opener-Policy: same-origin`.
- Open Graph card (1200×630, English), favicon, and an `apple-touch-icon` for Safari Favorites and the iOS home screen.
- Rate limits on reservations (5 per hour per IP) and admin logins (5 per 15 minutes per IP).

## How shops are read

| Shop | How | Notes |
|---|---|---|
| amazon.com | Product page in a cookie session with a US delivery ZIP | Seen from Canada, amazon.com hides prices of items that do not ship there. The app sets the ZIP through Amazon's own "Deliver to" dialog once per session. The ZIP is the postal code of the US address in the settings (10001 if empty). |
| amazon.ca | Product page, browser User-Agent, fetched with `curl` (installed in the image) | Price in CAD. In two full checks run back to back from the same host on 2026-11-09, curl read 11 of 11 pages; Go's own HTTP client read 5 of 11 and got a "Click the button below to continue shopping" page (HTTP 200) for the rest. Without curl (e.g. `go run` on a machine that lacks it) Go's client is used. |
| Amazon, no offer | Markers `unqualifiedBuyBox` / `buybox-see-all-buying-choices` or "Currently unavailable" | Shown as temporarily unavailable; the last known price is kept but hidden. |
| Amazon, not a product page | No `id="productTitle"` element (e.g. the "Click the button below to continue shopping" page amazon.ca sent on 2026-11-09 with HTTP 200) | Counted as a failed read, logged as "not a product page", and changes nothing on the gift. |
| Discogs | API at `api.discogs.com` with a personal access token (`DISCOGS_TOKEN`) | Pages are behind a Cloudflare challenge. Since 2026-12-01 the API refuses every request without credentials (HTTP 401), so without the token Discogs gifts get no price. `/master/…` and `/release/…` and `/sell/release/…` show the cheapest marketplace offer in USD as "from $X"; `/shop/item/…` and `/sell/item/…` show the listing's fixed price. Shown with "Data provided by Discogs"; hidden when older than six hours; cleared when nothing is for sale or the listing is sold. |
| Any other shop | OpenGraph tags and schema.org `Product` JSON-LD | Tried with a browser User-Agent and with the Facebook preview crawler's. |
| Stock, any other shop | First the shop's own data for the JSON-LD `sku` (sony.ca: `stockLevelStatus` in the page's `ng-state` script), then JSON-LD `offers.availability`, then the `product:availability` meta tag | `OutOfStock`, `SoldOut`, `Discontinued` (or "out of stock") mean temporarily unavailable; one offer or variant in stock is enough to count as available. |
| Sites that refuse non-browser clients | Not readable | Seen so far: eBay and Casio (Akamai Bot Manager), Best Buy Canada and LEGO (HTTP 403). The card is created with a note; title, price and picture are filled in by hand. |

Images are downloaded once and served from the app, so cards do not depend on the shop's image links.

## Architecture

```
 guests ──https──▶ Cloudflare ──tunnel──▶ cloudflared ──http://go-wishlist:8095──▶ go-wishlist (Go)
                                                                                    │
                                     shops, api.discogs.com ◀───────────────────────┤
                                     www.bankofcanada.ca (rates) ◀──────────────────┤
                                     smtp.resend.com:587 (STARTTLS) ◀───────────────┤
                                                                                    ▼
                                                              /data: wishlist.json, session.key, images/
```

| File | What it does |
|---|---|
| `main.go` | Start-up, graceful shutdown, `hashpw` sub-command |
| `config.go` | Environment variables |
| `app.go` | Routes, security and caching headers, same-origin check for POSTs, rendering, `robots.txt` and `noindex`, reservation expiry sweep, background jobs (none on a standby) |
| `store.go` | Data model and the JSON store: one mutex, atomic file replace; settings and addresses |
| `handlers_public.go` | List, reserve, reservation page, bought, cancel, language switch, images |
| `handlers_admin.go` | Login, gifts, ordering, refresh from the shop, settings, test email |
| `fetch.go` | Page fetching and OpenGraph / JSON-LD parsing, image download, region detection |
| `amazon.go` | amazon.com session with a US ZIP; amazon.ca; shop dispatch |
| `discogs.go` | Discogs API reader |
| `image.go` | Picture shrinking (standard library only: area-average downscale, JPEG encode), one-time shrinking of older pictures, picture sizes for the list |
| `prices.go` | Hourly price check |
| `sortorder.go` | Sort orders of the gift list, Bank of Canada exchange rates |
| `notify.go` | SMTP client (STARTTLS only), owner notices |
| `auth.go` | PBKDF2 password hash, HMAC-signed admin session cookie |
| `ratelimit.go` | Per-IP limits, client IP and country from Cloudflare headers |
| `i18n.go` | Russian and English texts of the public site, price and date formatting |
| `i18n_admin.go` | Russian and English texts of the admin panel; notes on what a shop page could not fill in |
| `tools/backup.sh` | Nightly backup of the data volume, `docker-compose.yml` and `.env` (cron, outside the binary) |
| `templates/`, `static/` | HTML templates, CSS, a small script for copying, tabs and drag ordering, and `theme.js` for the theme button; embedded into the binary |

Data lives in `wishlist.json` in the data volume. The gift list is in display order; reservations sit inside each gift with their secret token, the guest's email (kept until the gift is marked as bought) and expiry. A reservation is made under the store lock, so two guests can never take the same last unit.

## Running on a server

The host keeps only `docker-compose.yml` and `.env`; Compose builds the image straight from this repository.

| | |
|---|---|
| Compose project / container | `go-wishlist` |
| Network | `go-wishlist_net` |
| Volume | `go-wishlist_data` (`wishlist.json`, `session.key`, `images/`) |
| Port | `8095` |

```bash
mkdir -p ~/go-wishlist && cd ~/go-wishlist
curl -fsSLO https://raw.githubusercontent.com/WhyElEss/go-wishlist/main/docker-compose.yml
curl -fsSL -o .env https://raw.githubusercontent.com/WhyElEss/go-wishlist/main/.env.example
chmod 600 .env
docker compose build
docker compose run --rm -it go-wishlist hashpw
```

Put the printed `ADMIN_PASSWORD_HASH=...` line into `.env` (the input is hidden while typing), then:

```bash
docker compose up -d
```

The site is at `http://<host>:8095`, the admin panel at `/admin`.

Update (builds one exact commit, so the code and the version it reports match; the build runs `go vet` and the tests first):

```bash
cd ~/go-wishlist && REF=$(git ls-remote https://github.com/WhyElEss/go-wishlist.git main | cut -f1) && WISHLIST_REF=$REF docker compose build --build-arg VERSION=${REF:0:7} && docker compose up -d
```

`WISHLIST_REF` must be a full commit id or a branch: Docker cannot fetch an abbreviated commit id from GitHub. On a stop the app finishes requests and emails in flight for up to 25 seconds (`stop_grace_period: 30s` in the Compose file).

### Moving from the `wishlist` names

Until December 2026 the compose project, container, image, volume and network were all called `wishlist`. They are `go-wishlist` now, and the data volume is `go-wishlist_data`. An install made with the old file keeps its data in `wishlist_data`, which the new file does not use. Copy it once, with the old files still in place:

```bash
docker compose down                       # the old project, still named wishlist
docker volume create go-wishlist_data
docker run --rm -v wishlist_data:/from:ro -v go-wishlist_data:/to alpine cp -a /from/. /to/
curl -fsSLO https://raw.githubusercontent.com/WhyElEss/go-wishlist/main/docker-compose.yml
docker compose build && docker compose up -d
```

A tunnel container joined to `wishlist_net` has to join `go-wishlist_net` instead, and its route's service URL becomes `http://go-wishlist:8095`. Keep `wishlist_data` until the site is checked.

### Backups

[`tools/backup.sh`](tools/backup.sh) archives the data volume (`wishlist.json`, `session.key`, `images/`) together with `docker-compose.yml` and `.env`, while the wishlist keeps running, into `~/go-wishlist-backups` (mode 700, archives 600) and keeps the 14 newest archives. Run it from cron:

```
15 4 * * * /bin/bash /home/you/cron-tasks/go-wishlist-backup.sh
```

Restore with the wishlist stopped:

```bash
docker compose stop go-wishlist
docker run --rm --user 0 -v go-wishlist_data:/data -v ~/go-wishlist-backups:/b:ro \
  --entrypoint sh go-wishlist:local -c 'cd /data && tar -xzf /b/<archive> --strip-components=1 data/'
docker compose up -d
```

### Public hostname (Cloudflare Tunnel)

The tunnel runs as a separate Compose project, `~/cloudflared-<name>`, with `TUNNEL_TOKEN` in its own `.env` (mode 600). It joins `go-wishlist_net` and reaches the app as `http://go-wishlist:8095`, so the host port is not needed for it:

```yaml
services:
  cloudflared:
    image: cloudflare/cloudflared:latest
    container_name: cloudflared-<name>
    restart: always
    command: tunnel --no-autoupdate run
    environment:
      TUNNEL_TOKEN: ${TUNNEL_TOKEN}
    networks:
      - go-wishlist_net

networks:
  go-wishlist_net:
    external: true
```

In Cloudflare: **Networking → Tunnels → Create a tunnel**, copy the token, then **Routes → Add route → Published application** with the service URL `http://go-wishlist:8095`. Set `BASE_URL` in the app's `.env` to the public origin.

### Email

Guest emails and the owner's notices go out over SMTP with STARTTLS. Without `SMTP_HOST` the email field is hidden from guests, reservations work without it (the reservation page then shows its own link to copy), and no mail is sent. Use a service made for application mail, such as [Resend](https://resend.com): verify the domain there, add the DNS records it gives, and create a sending-only API key.

```
SMTP_HOST=smtp.resend.com
SMTP_PORT=587
SMTP_USER=resend
SMTP_PASSWORD=<API key>
SMTP_FROM=Wishlist <wishlist@example.com>
```

A personal iCloud Mail account is not a good fit: messages sent through `smtp.mail.me.com` from an app reached Apple addresses but were rejected for Gmail with `550 5.7.1 [CS101] Message rejected due to local policy`.

**Settings → Send test email** sends the real reservation email (with a sample gift, in the admin panel's current language) to an address you type in.

### A standby copy

A second box can run a copy that follows the first one's data and takes over when the first is gone. Set `STANDBY=on` in its `.env`:

- `/admin` answers 404: the copy has no admin pages;
- no reservation sweeps and no price checks run: the data is the primary's and is replaced by the next copy, so the standby's own changes would be lost and its emails would repeat the primary's;
- leave `SMTP_*` empty there, so no mail goes out and a guest who reserves on the standby sees the reservation link on the page.

Give it the primary's `BASE_URL`, so links and `canonical` name the real site; its own hostname then answers with `noindex`. Keeping the data in step (copying the `go-wishlist_data` volume) is up to the host. Moving to the standby for good is: stop the copying, remove `STANDBY=on`, add the `SMTP_*` lines, `docker compose up -d`. The admin password and the session key come with the copied data and `ADMIN_PASSWORD_HASH`.

## Configuration

See [.env.example](.env.example).

| Variable | Meaning |
|---|---|
| `ADMIN_PASSWORD_HASH` | Required. Output of `wishlist hashpw` (PBKDF2-SHA256, no `$` characters) |
| `BASE_URL` | Public origin, e.g. `https://wishlist.example.com`; used in email links and accepted as the Origin of form posts. Required when mail is on |
| `HOST_PORT` | Host port for the LAN (default 8095) |
| `TZ` | Time zone for dates and logs |
| `TRUST_PROXY_HEADERS` | Read the client IP and country from `CF-Connecting-IP` / `CF-IPCountry` (default `true`) |
| `PROXY_HOST` | The tunnel's container name (`cloudflared-<name>`). Set, those headers are believed only on requests from it, so a client on the LAN using `HOST_PORT` cannot pick its own IP and get past the login limit. A wrong name makes every visitor look like the tunnel (one shared limit): the log says `PROXY_HOST <name> is <address>` once it is found |
| `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASSWORD`, `SMTP_FROM` | Outgoing mail; see above |
| `NOTIFY_EMAIL` | Where the owner's notices go; empty means the `SMTP_FROM` address |
| `STANDBY` | `on` for a standby copy: no admin pages, no reservation sweeps, no price checks (see *A standby copy*). Default `off` |
| `DISCOGS_TOKEN` | Discogs personal access token (Discogs → Settings → Developers), sent as `Authorization: Discogs token=…`. Without it the Discogs API answers 401 and Discogs gifts show no price |

## Development

There are no dependencies beyond the Go standard library; the Docker image adds the `curl` program for amazon.ca pages. CI runs `gofmt`, `go vet`, `go test -race` and a `linux/arm64` build on every push.

```bash
go test ./...
DATA_DIR=./data ADMIN_PASSWORD_HASH=... go run .
```

## License

No license has been chosen yet.
