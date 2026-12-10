package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

type Config struct {
	Listen    string
	DataDir   string
	AdminHash string
	// BaseURL is the public origin (https://wishlist.example.com). It is used
	// for links in e-mails and as an accepted Origin for form posts.
	BaseURL string
	// TrustProxy makes the app read the client IP and country from the
	// Cloudflare headers (CF-Connecting-IP, CF-IPCountry).
	TrustProxy bool
	// ProxyHost is the tunnel's container name (cloudflared-<name>). When
	// set, the Cloudflare headers are only believed on requests from that
	// host, not from LAN clients using the published port.
	ProxyHost string

	// NotifyEmail receives the owner's reservation notices; empty means
	// the SMTP_FROM address.
	NotifyEmail string

	// DiscogsToken is a Discogs personal access token. Since 2026-12-01 the
	// Discogs API answers every request without one with HTTP 401.
	DiscogsToken string

	// Standby (STANDBY=on) is for a second copy that follows the primary's
	// data: no admin pages, no reservation sweeps and no price checks. Its
	// data is overwritten by the primary's, so its own writes would be lost
	// and its e-mails would repeat the primary's.
	Standby bool

	SMTPHost string
	SMTPPort string
	SMTPUser string
	SMTPPass string
	SMTPFrom string
}

func env(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return def
}

func loadConfig() (Config, error) {
	c := Config{
		Listen:      env("LISTEN_ADDR", ":8080"),
		DataDir:     env("DATA_DIR", "./data"),
		AdminHash:   env("ADMIN_PASSWORD_HASH", ""),
		BaseURL:     strings.TrimRight(env("BASE_URL", ""), "/"),
		TrustProxy:  env("TRUST_PROXY_HEADERS", "true") != "false",
		ProxyHost:   env("PROXY_HOST", ""),
		NotifyEmail: env("NOTIFY_EMAIL", ""),
		SMTPHost:    env("SMTP_HOST", ""),
		SMTPPort:    env("SMTP_PORT", "587"),
		SMTPUser:    env("SMTP_USER", ""),
		SMTPPass:    env("SMTP_PASSWORD", ""),
		SMTPFrom:    env("SMTP_FROM", ""),

		DiscogsToken: env("DISCOGS_TOKEN", ""),

		Standby: env("STANDBY", "off") == "on",
	}
	if c.AdminHash == "" {
		return c, errors.New("ADMIN_PASSWORD_HASH is not set; generate it with: wishlist hashpw")
	}
	if _, err := parseHash(c.AdminHash); err != nil {
		return c, fmt.Errorf("ADMIN_PASSWORD_HASH: %w", err)
	}
	if c.SMTPHost != "" && c.BaseURL == "" {
		return c, errors.New("SMTP_HOST is set but BASE_URL is empty: e-mails need BASE_URL for their links")
	}
	return c, nil
}
