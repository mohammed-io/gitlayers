package framework

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.laravel.com/routing"
)

// newTestApp builds the application with one echoing route and one
// method-restricted route, the two shapes the server registers.
func newTestApp(t *testing.T) http.Handler {
	t.Helper()
	handler, err := New(func(route *routing.Router) {
		route.Handle("GET /api/items/{id}", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			io.WriteString(w, "id="+r.PathValue("id"))
		}))
		route.Handle("POST /api/items", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusCreated)
		}))
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return handler
}

func serve(handler http.Handler, method, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	return rec
}

func TestRoutesDispatchByMethodAndPathValue(t *testing.T) {
	handler := newTestApp(t)

	got := serve(handler, http.MethodGet, "/api/items/7")
	if got.Code != http.StatusOK || got.Body.String() != "id=7" {
		t.Fatalf("GET /api/items/7 = %d %q, want 200 id=7", got.Code, got.Body.String())
	}
	if created := serve(handler, http.MethodPost, "/api/items"); created.Code != http.StatusCreated {
		t.Fatalf("POST /api/items = %d, want 201", created.Code)
	}
}

func TestUnmatchedRoutesAnswerAsServeMuxDid(t *testing.T) {
	handler := newTestApp(t)

	notFound := serve(handler, http.MethodGet, "/nope")
	if notFound.Code != http.StatusNotFound || notFound.Body.String() != "404 page not found\n" {
		t.Fatalf("GET /nope = %d %q, want plain 404", notFound.Code, notFound.Body.String())
	}
	if ct := notFound.Header().Get("Content-Type"); ct != "text/plain; charset=utf-8" {
		t.Fatalf("404 Content-Type = %q, want text/plain", ct)
	}

	wrongMethod := serve(handler, http.MethodPut, "/api/items/7")
	if wrongMethod.Code != http.StatusMethodNotAllowed {
		t.Fatalf("PUT /api/items/7 = %d, want 405", wrongMethod.Code)
	}
	if body := wrongMethod.Body.String(); body != "Method Not Allowed\n" {
		t.Fatalf("405 body = %q, want plain Method Not Allowed", body)
	}
	if allow := wrongMethod.Header().Get("Allow"); !strings.Contains(allow, "GET") {
		t.Fatalf("405 Allow = %q, want the supported methods", allow)
	}
}

func TestAddsNoFrameworkHeadersToHandlerResponses(t *testing.T) {
	handler := newTestApp(t)

	got := serve(handler, http.MethodGet, "/api/items/7")
	for _, header := range []string{"X-Frame-Options", "Vary", "X-Content-Type-Options"} {
		if v := got.Header().Get(header); v != "" {
			t.Fatalf("handler response carries %s: %q; the global stack must stay empty", header, v)
		}
	}
}

func TestRouteConflictFailsToBuild(t *testing.T) {
	_, err := New(func(route *routing.Router) {
		route.Handle("GET /dup", http.NotFoundHandler())
		route.Handle("GET /dup", http.NotFoundHandler())
	})
	if err == nil {
		t.Fatal("two identical routes built without error")
	}
}
