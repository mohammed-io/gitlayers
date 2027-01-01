package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mohammed-io/gitlayers/internal/tunnel"
)

const (
	phoneHost = "calm-blue-test-link.trycloudflare.com"
	phoneURL  = "https://" + phoneHost
)

var testProvider, _ = tunnel.Get("")

type fakeTunnel struct {
	done chan struct{}
	once sync.Once
}

func (f *fakeTunnel) URL() string           { return phoneURL }
func (f *fakeTunnel) Done() <-chan struct{} { return f.done }
func (f *fakeTunnel) Stop()                 { f.once.Do(func() { close(f.done) }) }

func newFakeTunnel() *fakeTunnel { return &fakeTunnel{done: make(chan struct{})} }

// shared starts a gate in front of a server with two projects, "mine" and
// "other", recording what reaches it.
func shared(t *testing.T) (gate *shareGate, seen *[]*http.Request) {
	t.Helper()
	seen = &[]*http.Request{}
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*seen = append(*seen, r)
		if r.URL.Path == "/api/projects" && r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`[{"id":"mine","repo":"a"},{"id":"other","repo":"b"}]`))
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	gate, err := newShareGate(next, "localhost:55492", func(r *http.Request) *http.Request { return r })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(gate.close)
	gate.setPublicURL(phoneURL)
	return gate, seen
}

func phone(gate http.Handler, method, path, key, origin string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	r.Host = phoneHost
	if key != "" {
		r.AddCookie(&http.Cookie{Name: shareCookie, Value: key})
	}
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	w := httptest.NewRecorder()
	gate.ServeHTTP(w, r)
	return w
}

func TestPairingLinkSetsTheKeyCookie(t *testing.T) {
	gate, _ := shared(t)
	w := phone(gate, "GET", strings.TrimPrefix(gate.pairURL(phoneURL, "mine"), phoneURL), "", "")
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/" {
		t.Fatalf("pairing answered %d %q", w.Code, w.Header().Get("Location"))
	}
	cookie := w.Result().Cookies()[0]
	if cookie.Value != gate.key("mine") || !cookie.HttpOnly || !cookie.Secure {
		t.Fatalf("cookie = %+v", cookie)
	}
	// A key cannot be rescoped, and another gate's key opens nothing.
	_, signature, _ := strings.Cut(gate.key("mine"), ".")
	old, _ := shared(t)
	for _, bad := range []string{"wrong", "." + signature, "other." + signature, old.key("")} {
		if got := phone(gate, "GET", sharePairPath+"?t="+bad, "", ""); got.Code != http.StatusUnauthorized {
			t.Fatalf("key %q answered %d", bad, got.Code)
		}
	}
}

func TestPhoneRequests(t *testing.T) {
	const own = "/api/projects/mine/sessions/s"
	const theirs = "/api/projects/other/sessions/s"
	// want is the answer with a key for all projects; one with a key for "mine".
	cases := []struct {
		name, method, path, origin string
		every, one                 int
	}{
		{name: "page", method: "GET", path: "/", every: 204, one: 204},
		{name: "read own", method: "GET", path: own, every: 204, one: 204},
		{name: "read another project", method: "GET", path: theirs, every: 204, one: 403},
		{name: "read another project's files", method: "GET", path: "/api/projects/other/change-stack/files/a.go", every: 204, one: 403},
		{name: "server status", method: "GET", path: "/api/status", every: 204, one: 403},
		{name: "pull worktrees", method: "GET", path: "/api/pulls/worktrees", every: 204, one: 403},
		{name: "comment", method: "POST", path: own + "/feedback", origin: phoneURL, every: 204, one: 204},
		{name: "comment elsewhere", method: "POST", path: theirs + "/feedback", origin: phoneURL, every: 204, one: 403},
		{name: "decide a hunk", method: "PUT", path: own + "/hunks/h/decision", origin: phoneURL, every: 204, one: 204},
		{name: "submit", method: "POST", path: own + "/submit-review", origin: phoneURL, every: 204, one: 204},
		{name: "submit elsewhere", method: "POST", path: theirs + "/submit-review", origin: phoneURL, every: 204, one: 403},
		{name: "comment from another site", method: "POST", path: own + "/feedback", origin: "https://evil.example", every: 403, one: 403},
		{name: "comment with no origin", method: "POST", path: own + "/feedback", every: 403, one: 403},
		{name: "change settings", method: "PUT", path: "/api/settings/models", origin: phoneURL, every: 403, one: 403},
		{name: "add a project", method: "POST", path: "/api/projects", origin: phoneURL, every: 403, one: 403},
		{name: "edit code", method: "POST", path: "/api/projects/mine/apply-suggestion", origin: phoneURL, every: 403, one: 403},
		{name: "install an adapter", method: "POST", path: "/api/harnesses/codex/install", origin: phoneURL, every: 403, one: 403},
		{name: "run the pipeline", method: "POST", path: "/api/projects/mine/change-stack/pipeline/retry", origin: phoneURL, every: 403, one: 403},
		{name: "act on GitHub", method: "POST", path: "/api/pulls/action", origin: phoneURL, every: 403, one: 403},
		{name: "read the key", method: "GET", path: "/api/tunnel", every: 403, one: 403},
		{name: "start an agent by reading", method: "GET", path: "/api/settings/models/codex", every: 403, one: 403},
		{name: "stream", method: "GET", path: "/api/projects/mine/change-stack/pipeline/stream", every: 403, one: 403},
	}
	for _, tc := range cases {
		for scope, want := range map[string]int{"": tc.every, "mine": tc.one} {
			t.Run(tc.name+" with key "+scope, func(t *testing.T) {
				gate, seen := shared(t)
				if got := phone(gate, tc.method, tc.path, gate.key(scope), tc.origin).Code; got != want {
					t.Fatalf("answered %d, want %d", got, want)
				}
				if want != 204 {
					if len(*seen) != 0 {
						t.Fatal("a refused request reached the server")
					}
					return
				}
				got := (*seen)[0]
				if got.Host != "localhost:55492" || got.RemoteAddr != shareRemoteAddr || got.Header.Get("Cookie") != "" || got.Header.Get("Origin") != "" {
					t.Fatalf("forwarded with host %q addr %q headers %v", got.Host, got.RemoteAddr, got.Header)
				}
			})
		}
	}
	t.Run("no key", func(t *testing.T) {
		gate, _ := shared(t)
		if got := phone(gate, "GET", "/api/projects", "", "").Code; got != http.StatusUnauthorized {
			t.Fatalf("answered %d", got)
		}
	})
}

func TestProjectListShowsOnlyTheKeysProject(t *testing.T) {
	gate, _ := shared(t)
	for scope, want := range map[string]int{"": 2, "mine": 1, "gone": 0} {
		var list []map[string]any
		body := phone(gate, "GET", "/api/projects", gate.key(scope), "").Body.Bytes()
		if err := json.Unmarshal(body, &list); err != nil || len(list) != want {
			t.Fatalf("key %q lists %s", scope, body)
		}
		if scope == "mine" && list[0]["id"] != "mine" {
			t.Fatalf("listed %v", list)
		}
	}
}

func TestGateRefusesOtherHosts(t *testing.T) {
	gate, _ := shared(t)
	r := httptest.NewRequest("GET", "/", nil)
	r.Host = "localhost:1234"
	r.AddCookie(&http.Cookie{Name: shareCookie, Value: gate.key("")})
	w := httptest.NewRecorder()
	gate.ServeHTTP(w, r)
	if w.Code != http.StatusNotFound {
		t.Fatalf("answered %d", w.Code)
	}
}

func gateOf(t *testing.T) func() (*shareGate, error) {
	t.Helper()
	return func() (*shareGate, error) {
		return newShareGate(http.NotFoundHandler(), "localhost:1", func(r *http.Request) *http.Request { return r })
	}
}

func TestConcurrentStartsMakeOneTunnel(t *testing.T) {
	var mu sync.Mutex
	starts := 0
	release := make(chan struct{})
	s := &share{start: func(context.Context, tunnel.Provider, string) (liveTunnel, error) {
		mu.Lock()
		starts++
		mu.Unlock()
		<-release
		return newFakeTunnel(), nil
	}}
	t.Cleanup(func() { s.stop() })
	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// A caller that arrives after the start finished finds it on.
			if err := s.open(context.Background(), testProvider, gateOf(t)); err != nil {
				t.Error(err)
			}
		}()
	}
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()
	if starts != 1 {
		t.Fatalf("started %d tunnels", starts)
	}
	every, one := s.state(""), s.state("mine")
	if every.State != shareOn || every.Provider != testProvider.ID || !strings.HasPrefix(every.URL, phoneURL+sharePairPath+"?t=") {
		t.Fatalf("state = %+v", every)
	}
	if every.URL == one.URL {
		t.Fatal("a project's link is the link to everything")
	}
}

func TestStartsAreSpacedOutAndBackOffWhenRateLimited(t *testing.T) {
	now := time.Unix(0, 0)
	fail := errors.New("no network")
	starts := 0
	s := &share{
		now: func() time.Time { return now },
		start: func(context.Context, tunnel.Provider, string) (liveTunnel, error) {
			starts++
			return nil, fail
		},
	}
	try := func(id string) error {
		p, _ := tunnel.Get(id)
		return s.open(context.Background(), p, gateOf(t))
	}

	if err := try("cloudflared"); !errors.Is(err, fail) {
		t.Fatal(err)
	}
	if s.state("").Error != "no network" {
		t.Fatalf("state = %+v", s.state(""))
	}
	if err := try("cloudflared"); !errors.Is(err, errShareCooldown) {
		t.Fatalf("an immediate retry: %v", err)
	}
	now, fail = now.Add(shareCooldown), tunnel.ErrRateLimited
	if err := try("cloudflared"); !errors.Is(err, tunnel.ErrRateLimited) {
		t.Fatal(err)
	}
	now = now.Add(shareRateBackoff - time.Second)
	if err := try("cloudflared"); !errors.Is(err, errShareCooldown) {
		t.Fatalf("a retry while backing off: %v", err)
	}
	if err := try("tailscale"); !errors.Is(err, tunnel.ErrRateLimited) {
		t.Fatalf("another provider was held back: %v", err)
	}
	if starts != 3 {
		t.Fatalf("started %d times", starts)
	}
}

func TestStopCancelsAStartInProgress(t *testing.T) {
	started := make(chan struct{})
	s := &share{start: func(ctx context.Context, _ tunnel.Provider, _ string) (liveTunnel, error) {
		close(started)
		<-ctx.Done()
		return nil, ctx.Err()
	}}
	result := make(chan error, 1)
	go func() { result <- s.open(context.Background(), testProvider, gateOf(t)) }()
	<-started
	if !s.stop() {
		t.Fatal("stop found nothing")
	}
	if err := <-result; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if st := s.state(""); st.State != shareOff || st.Error != "" {
		t.Fatalf("state = %+v", st)
	}
}

func TestATunnelThatDiesTurnsSharingOff(t *testing.T) {
	tun := newFakeTunnel()
	s := &share{start: func(context.Context, tunnel.Provider, string) (liveTunnel, error) { return tun, nil }}
	if err := s.open(context.Background(), testProvider, gateOf(t)); err != nil {
		t.Fatal(err)
	}
	tun.Stop()
	deadline := time.Now().Add(2 * time.Second)
	for s.state("").State != shareOff {
		if time.Now().After(deadline) {
			t.Fatal("still on")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if s.state("").Error == "" {
		t.Fatal("no explanation")
	}
}

func TestTunnelRoutes(t *testing.T) {
	app := newTestServer(t, makeRepo(t))
	app.share.start = func(context.Context, tunnel.Provider, string) (liveTunnel, error) { return newFakeTunnel(), nil }
	ask := func(method, path, remote string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		r.RemoteAddr = remote
		w := httptest.NewRecorder()
		app.Handler().ServeHTTP(w, r)
		return w
	}
	for name, route := range map[string]struct{ method, path string }{
		"status":  {"GET", "/api/tunnel"},
		"start":   {"POST", "/api/tunnel"},
		"stop":    {"DELETE", "/api/tunnel"},
		"install": {"POST", "/api/tunnel/install"},
	} {
		t.Run(name+" only from this computer", func(t *testing.T) {
			w := ask(route.method, route.path, shareRemoteAddr)
			var body map[string]string
			_ = json.Unmarshal(w.Body.Bytes(), &body)
			if w.Code != http.StatusForbidden || body["error"] != errNotThisComputer.Error() {
				t.Fatalf("answered %d %s", w.Code, w.Body)
			}
		})
	}
	const local = "127.0.0.1:5000"
	if w := ask("GET", "/api/tunnel?project=nope", local); w.Code != http.StatusNotFound {
		t.Fatalf("an unknown project answered %d", w.Code)
	}
	var status tunnelStatus
	w := ask("GET", "/api/tunnel", local)
	if err := json.Unmarshal(w.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if status.State != shareOff || len(status.Providers) != 2 || status.Providers[0].ID != "cloudflared" || status.Providers[1].ID != "tailscale" {
		t.Fatalf("status = %+v", status)
	}
}
