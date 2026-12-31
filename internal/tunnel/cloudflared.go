package tunnel

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// ErrRateLimited means Cloudflare refused to hand out another tunnel.
var ErrRateLimited = errors.New("cloudflare is rate limiting new tunnels; try again in a few minutes")

// cloudflared makes a Cloudflare quick tunnel: a public address, no account.
var cloudflared = Provider{
	ID:          "cloudflared",
	Name:        "Cloudflare",
	About:       "Works on any network, with no account. The link is public, protected by the key in the QR code, and Cloudflare can see the traffic.",
	DownloadURL: "https://developers.cloudflare.com/tunnel/downloads/",
	binary:      "cloudflared",
	elsewhere:   []string{"/opt/homebrew/bin/cloudflared", "/usr/local/bin/cloudflared"},
	install:     []string{"brew", "install", "cloudflared"},
	args: func(target string) []string {
		return []string{"tunnel", "--no-autoupdate", "--grace-period", "1s", "--url", target}
	},
	reader: func() reader { return &cloudflaredReader{} },
}

// cloudflared prints the URL alone inside a box. Matching the box keeps error
// lines that mention api.trycloudflare.com from being taken for the URL.
var boxedURL = regexp.MustCompile(`\|\s+(https://[a-z0-9]+(?:-[a-z0-9]+)+\.trycloudflare\.com)\s+\|`)

type cloudflaredReader struct {
	found       string
	connected   bool
	lastError   string
	rateLimited bool
}

func (r *cloudflaredReader) line(s string) {
	if m := boxedURL.FindStringSubmatch(s); m != nil {
		r.found = m[1]
	}
	if strings.Contains(s, "Registered tunnel connection") {
		r.connected = true
	}
	lower := strings.ToLower(s)
	if strings.Contains(lower, "429 too many requests") || strings.Contains(lower, "status_code=429") || strings.Contains(lower, "error code: 1015") {
		r.rateLimited = true
	}
	// Lines look like "<time> ERR message"; some failures carry no level.
	if _, message, found := strings.Cut(s, " ERR "); found {
		r.lastError = strings.TrimSpace(message)
	} else if strings.HasPrefix(lower, "failed ") {
		r.lastError = strings.TrimSpace(s)
	}
}

// The URL is printed first and does not work until there is a connection.
func (r *cloudflaredReader) url() string {
	if !r.connected {
		return ""
	}
	return r.found
}

func (r *cloudflaredReader) blocked() error { return nil }

func (r *cloudflaredReader) failure(what string) error {
	switch {
	case r.rateLimited:
		return ErrRateLimited
	case r.lastError != "":
		return fmt.Errorf("%s: %s", what, r.lastError)
	default:
		return errors.New(what)
	}
}
