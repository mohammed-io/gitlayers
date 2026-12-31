package tunnel

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// tailscalePort keeps clear of 443, which a person's own serve setup is
// likeliest to use. A foreground serve never replaces an existing one.
const tailscalePort = "8443"

// tailscale serves to the person's own tailnet (`tailscale serve`, not
// `funnel`), for as long as the command runs.
var tailscale = Provider{
	ID:          "tailscale",
	Name:        "Tailscale",
	About:       "Only devices signed in to your tailnet can open the link. Your phone needs the Tailscale app, signed in.",
	Private:     true,
	DownloadURL: "https://tailscale.com/download",
	binary:      "tailscale",
	elsewhere: []string{
		"/usr/local/bin/tailscale",
		"/opt/homebrew/bin/tailscale",
		"/Applications/Tailscale.app/Contents/MacOS/Tailscale",
	},
	args: func(target string) []string {
		return []string{"serve", "--https=" + tailscalePort, target}
	},
	reader: func() reader { return &tailscaleReader{} },
}

var (
	tailnetURL = regexp.MustCompile(`^\s*(https://[a-z0-9-]+(?:\.[a-z0-9-]+)*\.ts\.net(?::\d+)?)/?\s*$`)
	// Printed when the tailnet has to allow Serve first; the command then waits.
	enableURL = regexp.MustCompile(`https://login\.tailscale\.com/f/\S+`)
)

type tailscaleReader struct {
	found   string
	serving bool
	enable  string
	last    string
}

func (r *tailscaleReader) line(s string) {
	if m := tailnetURL.FindStringSubmatch(s); m != nil {
		r.found = m[1]
	}
	if strings.Contains(s, "Press Ctrl+C to exit") {
		r.serving = true
	}
	if m := enableURL.FindString(s); m != "" {
		r.enable = m
	}
	if text := strings.TrimSpace(s); text != "" {
		r.last = text
	}
}

func (r *tailscaleReader) url() string {
	if !r.serving {
		return ""
	}
	return r.found
}

func (r *tailscaleReader) blocked() error {
	if r.enable == "" {
		return nil
	}
	return errors.New("Serve is not turned on for your tailnet. Turn it on at " + r.enable + " and try again")
}

func (r *tailscaleReader) failure(what string) error {
	if r.last != "" {
		return fmt.Errorf("%s: %s", what, r.last)
	}
	return errors.New(what)
}
