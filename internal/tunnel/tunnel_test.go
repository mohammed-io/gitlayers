package tunnel

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Lines captured from cloudflared 2026.10.0.
const (
	urlLine   = "2026-12-31T10:20:48Z INF |  https://talent-becoming-awesome-temp.trycloudflare.com                                    |"
	connected = "2026-12-31T10:20:49Z INF Registered tunnel connection connIndex=0 connection=468ae841 event=0 protocol=quic"
	publicURL = "https://talent-becoming-awesome-temp.trycloudflare.com"
)

func fake(t *testing.T, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script")
	}
	path := filepath.Join(t.TempDir(), "cloudflared")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func say(line string) string { return "echo '" + line + "' >&2\n" }

func start(t *testing.T, bin string, wait time.Duration) (*Tunnel, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	return Start(ctx, cloudflared, bin, "http://127.0.0.1:1")
}

// Lines captured from tailscale 1.104.7.
const tailnet = "https://my-mac.tail1234.ts.net:8443"

var served = say("Available within your tailnet:") + say("") + say(tailnet+"/") +
	say("|-- proxy http://127.0.0.1:55981") + say("") + say("Press Ctrl+C to exit.")

func TestTailscale(t *testing.T) {
	run := func(body string, wait time.Duration) (*Tunnel, error) {
		ctx, cancel := context.WithTimeout(context.Background(), wait)
		defer cancel()
		return Start(ctx, tailscale, fake(t, body), "http://127.0.0.1:55981")
	}
	t.Run("address once serving", func(t *testing.T) {
		tun, err := run(served+"exec sleep 30", 20*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer tun.Stop()
		if tun.URL() != tailnet {
			t.Fatalf("URL = %q", tun.URL())
		}
	})
	t.Run("serve not enabled fails at once", func(t *testing.T) {
		began := time.Now()
		tun, err := run(say("Serve is not enabled on your tailnet.")+say("To enable, visit:")+
			say("         https://login.tailscale.com/f/serve?node=abc")+"exec sleep 30", 20*time.Second)
		if err == nil {
			tun.Stop()
			t.Fatal("expected an error")
		}
		if !strings.Contains(err.Error(), "https://login.tailscale.com/f/serve?node=abc") || time.Since(began) > 10*time.Second {
			t.Fatalf("error = %v after %s", err, time.Since(began))
		}
	})
	t.Run("says why it gave up", func(t *testing.T) {
		_, err := run(say("foreground listener already exists for port 8443")+"exit 1", 20*time.Second)
		if err == nil || !strings.Contains(err.Error(), "already exists") {
			t.Fatalf("error = %v", err)
		}
	})
}

func TestStartReturnsTheURLOnceConnected(t *testing.T) {
	tun, err := start(t, fake(t, say(urlLine)+"sleep 0.2\n"+say(connected)+"exec sleep 30"), 20*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if tun.URL() != publicURL {
		t.Fatalf("URL = %q", tun.URL())
	}
	tun.Stop()
	tun.Stop()
	select {
	case <-tun.Done():
	default:
		t.Fatal("process still running after Stop")
	}
}

func TestStartFailures(t *testing.T) {
	cases := []struct {
		name, body, want string
		wait             time.Duration
		is               error
	}{
		{name: "URL but never connected", body: say(urlLine) + "exec sleep 30", wait: 500 * time.Millisecond, want: "did not connect"},
		{
			name: "exits with an error that names the API host",
			body: say(`2026-12-31T10:00:00Z ERR failed to request quick Tunnel: Post "https://api.trycloudflare.com/tunnel": no route`),
			wait: 20 * time.Second, want: "no route",
		},
		{name: "rate limited", body: say("429 Too Many Requests") + "exit 1", wait: 20 * time.Second, is: ErrRateLimited},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tun, err := start(t, fake(t, tc.body), tc.wait)
			if err == nil {
				tun.Stop()
				t.Fatalf("expected an error, got %q", tun.URL())
			}
			if tc.is != nil && !errors.Is(err, tc.is) {
				t.Fatalf("error = %v, want %v", err, tc.is)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want it to mention %q", err, tc.want)
			}
		})
	}
}

func TestUnboxedAddressesAreNotTheURL(t *testing.T) {
	tun, err := start(t, fake(t, say("see https://some-other-name.trycloudflare.com for help")+say(connected)+"exec sleep 30"), 500*time.Millisecond)
	if err == nil {
		tun.Stop()
		t.Fatalf("took %q for the tunnel URL", tun.URL())
	}
}

func TestOutputArrivingInPiecesIsStillRead(t *testing.T) {
	out := &lines{reader: cloudflared.reader(), settled: make(chan struct{})}
	whole := urlLine + "\n" + connected + "\n"
	for i := 0; i < len(whole); i += 7 {
		_, _ = out.Write([]byte(whole[i:min(i+7, len(whole))]))
	}
	select {
	case <-out.settled:
	default:
		t.Fatal("not ready")
	}
	if got, _ := out.result(); got != publicURL {
		t.Fatalf("URL = %q", got)
	}
}
