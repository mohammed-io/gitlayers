package server

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
)

// The gate is the only thing the tunnel can reach. The server has no login of
// its own, so the gate asks for the key in the QR code, lets a phone read and
// review, and refuses everything that changes this computer: settings,
// installs, projects, code edits, agent runs and GitHub actions.
//
// A key is signed for one scope: a single project, or "" for every project.
// A project's key reaches nothing that belongs to another project.

const (
	sharePairPath = "/_pair"
	shareCookie   = "gitlayers_share"
	// A forwarded request must never pass for one from this computer.
	shareRemoteAddr = "0.0.0.0:0"
)

// shareReviewWrites are the only changes a phone may make.
var shareReviewWrites = []string{
	"POST /api/projects/{project}/sessions",
	"POST /api/projects/{project}/sessions/{id}/feedback",
	"DELETE /api/projects/{project}/sessions/{id}/feedback/{feedback}",
	"PATCH /api/projects/{project}/sessions/{id}/feedback/{feedback}/resolve",
	"POST /api/projects/{project}/sessions/{id}/feedback/send-to-agent",
	"POST /api/projects/{project}/sessions/{id}/submit-review",
	"PUT /api/projects/{project}/sessions/{id}/hunks/{hunk}/decision",
	"DELETE /api/projects/{project}/sessions/{id}/hunks/{hunk}/decision",
	"POST /api/projects/{project}/sessions/{id}/hunks/{hunk}/questions",
}

// shareRefusedReads are the reads that are not plain reads: sharing's own
// state, ones that start an agent program, and streams, which the gate does
// not offer because quick tunnels cannot carry them.
var shareRefusedReads = []string{
	"GET /api/tunnel",
	"GET /api/settings/models/{provider}",
	"GET /api/projects/{project}/sessions/{id}/questions/{question}/stream",
	"GET /api/projects/{project}/change-stack/pipeline/stream",
}

// shareProjectReads is everything a one-project key may read from the API,
// besides the project list. Reads not listed here could name other projects.
var shareProjectReads = []string{
	"GET /api/projects/{project}/{rest...}",
	"GET /api/pulls/project/{project}",
	"GET /api/pulls/project/{project}/conversation",
}

// shareCommonReads name no project.
var shareCommonReads = []string{"GET /api/health", "GET /api/harnesses", "GET /api/settings/models"}

type shareScope struct{}

type shareGate struct {
	// canonical resolves project IDs before the allow-list reads them.
	canonical func(*http.Request) *http.Request

	secret   []byte
	listener net.Listener
	server   *http.Server
	public   atomic.Pointer[url.URL]
	every    *http.ServeMux // a key for all projects
	one      *http.ServeMux // a key for one project
}

// newShareGate listens on a fresh loopback port and forwards what passes to
// next, addressed as localHost so the server's own Host guard accepts it.
func newShareGate(next http.Handler, localHost string, canonical func(*http.Request) *http.Request) (*shareGate, error) {
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return nil, err
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	g := &shareGate{canonical: canonical, secret: secret, listener: listener, every: http.NewServeMux(), one: http.NewServeMux()}

	forward := func(w http.ResponseWriter, r *http.Request) {
		out := r.Clone(r.Context())
		out.Host, out.RemoteAddr = localHost, shareRemoteAddr
		for _, name := range []string{"Origin", "Referer", "Cookie"} {
			out.Header.Del(name)
		}
		if strings.HasPrefix(out.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, out)
	}
	refuse := func(w http.ResponseWriter, _ *http.Request) {
		writeResponse(w, textResponse(http.StatusForbidden, "This is turned off for phones. Do it on your computer."))
	}
	ownProject := func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("project") != r.Context().Value(shareScope{}) {
			refuse(w, r)
			return
		}
		forward(w, r)
	}
	// The project list, cut down to the key's project.
	ownList := func(w http.ResponseWriter, r *http.Request) {
		all := httptest.NewRecorder()
		forward(all, r)
		var list []map[string]any
		if all.Code != http.StatusOK || json.Unmarshal(all.Body.Bytes(), &list) != nil {
			refuse(w, r)
			return
		}
		own := []map[string]any{}
		for _, p := range list {
			if p["id"] == r.Context().Value(shareScope{}) {
				own = append(own, p)
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		writeResponse(w, jsonResponse(http.StatusOK, own))
	}

	g.every.HandleFunc("GET /", forward)
	g.one.HandleFunc("GET /", forward) // the page and its assets
	g.one.HandleFunc("GET /api/", refuse)
	g.one.HandleFunc("GET /api/projects", ownList)
	for _, pattern := range shareProjectReads {
		g.one.HandleFunc(pattern, ownProject)
	}
	for _, pattern := range shareCommonReads {
		g.one.HandleFunc(pattern, forward)
	}
	for _, pattern := range shareReviewWrites {
		g.every.HandleFunc(pattern, forward)
		g.one.HandleFunc(pattern, ownProject)
	}
	for _, pattern := range shareRefusedReads {
		g.every.HandleFunc(pattern, refuse)
		g.one.HandleFunc(pattern, refuse)
	}
	g.every.HandleFunc("/", refuse)
	g.one.HandleFunc("/", refuse)

	g.server = newHTTPServer(g)
	go func() { _ = g.server.Serve(listener) }()
	return g, nil
}

func (g *shareGate) target() string { return "http://" + g.listener.Addr().String() }

// setPublicURL tells the gate its tunnel address. Until then it refuses all.
func (g *shareGate) setPublicURL(raw string) {
	if u, err := url.Parse(raw); err == nil {
		g.public.Store(u)
	}
}

// key is the secret that opens one scope. It carries the scope and a
// signature, so the gate keeps no list of the keys it gave out.
func (g *shareGate) key(scope string) string {
	mac := hmac.New(sha256.New, g.secret)
	mac.Write([]byte(scope))
	return scope + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// scopeOf returns the scope a key opens, if the gate signed it.
func (g *shareGate) scopeOf(key string) (string, bool) {
	dot := strings.LastIndexByte(key, '.')
	if dot < 0 || !hmac.Equal([]byte(key), []byte(g.key(key[:dot]))) {
		return "", false
	}
	return key[:dot], true
}

// pairURL is the link in the QR code.
func (g *shareGate) pairURL(public, scope string) string {
	return public + sharePairPath + "?t=" + url.QueryEscape(g.key(scope))
}

func (g *shareGate) close() { _ = g.server.Close() }

func (g *shareGate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	r = g.canonical(r)
	public := g.public.Load()
	if public == nil || r.Host != public.Host {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}
	// The key is in the pairing link; keep it out of any Referer header.
	w.Header().Set("Referrer-Policy", "no-referrer")

	if r.Method == http.MethodGet && r.URL.Path == sharePairPath {
		key := r.URL.Query().Get("t")
		if _, ok := g.scopeOf(key); !ok {
			http.Error(w, "This link has expired. Scan the QR code again.", http.StatusUnauthorized)
			return
		}
		http.SetCookie(w, &http.Cookie{
			Name: shareCookie, Value: key, Path: "/",
			HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
		})
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	var scope string
	var ok bool
	if c, err := r.Cookie(shareCookie); err == nil {
		scope, ok = g.scopeOf(c.Value)
	}
	if !ok {
		http.Error(w, "Scan the QR code on your computer to open this.", http.StatusUnauthorized)
		return
	}
	if stateChanging(r.Method) && r.Header.Get("Origin") != "https://"+public.Host {
		http.Error(w, "Cross-origin request refused", http.StatusForbidden)
		return
	}
	if scope == "" {
		g.every.ServeHTTP(w, r)
		return
	}
	g.one.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), shareScope{}, scope)))
}
