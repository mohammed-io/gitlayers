package framework

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"go.laravel.com/routing"
	"go.laravel.com/schedule"
	"go.laravel.com/web"
)

// newTestApp builds the application with one echoing route and one
// method-restricted route, the two shapes the server registers.
func newTestApp(t *testing.T) http.Handler {
	t.Helper()
	handler, err := New(slog.Default(), func(route *routing.Router) {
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
	_, err := New(slog.Default(), func(route *routing.Router) {
		route.Handle("GET /dup", http.NotFoundHandler())
		route.Handle("GET /dup", http.NotFoundHandler())
	})
	if err == nil {
		t.Fatal("two identical routes built without error")
	}
}

// Bodies larger than Laravel's 2 MiB default reach the handler whole: the
// handlers decide their own limits, as they did under net/http.
func TestRequestBodiesAreNotCutShort(t *testing.T) {
	handler, err := New(slog.Default(), func(route *routing.Router) {
		route.Handle("POST /api/upload", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			io.WriteString(w, strconv.Itoa(len(body)))
		}))
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	const size = 5 << 20
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/upload", strings.NewReader(strings.Repeat("a", size))))
	if rec.Code != http.StatusOK || rec.Body.String() != strconv.Itoa(size) {
		t.Fatalf("POST 5 MiB = %d %q, want 200 %d", rec.Code, rec.Body.String(), size)
	}
}

// A panicking API handler answers with the JSON 500 the UI renders; a
// panicking page route is not turned into JSON.
func TestPanicsOnAPIRoutesAnswerJSON(t *testing.T) {
	handler, err := New(slog.Default(), func(route *routing.Router) {
		route.Get("/api/boom", func(*web.Request) *web.Response { panic("boom") })
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	rec := serve(handler, http.MethodGet, "/api/boom")
	if rec.Code != http.StatusInternalServerError || rec.Body.String() != `{"error":"internal server error"}`+"\n" {
		t.Fatalf("panic on /api = %d %q, want the JSON 500", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("panic Content-Type = %q, want application/json", ct)
	}
}

// The framework logs through the logger it is given, so a panic it recovers
// is recorded in the process's log rather than on another stream.
func TestFrameworkLogsThroughTheGivenLogger(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	handler, err := New(logger, func(route *routing.Router) {
		route.Get("/api/boom", func(*web.Request) *web.Response { panic("boom") })
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	serve(handler, http.MethodGet, "/api/boom")
	if !strings.Contains(logs.String(), "boom") {
		t.Fatalf("recovered panic missing from the given logger: %q", logs.String())
	}
}

// Scheduled tasks are registered through Laravel's scheduler, run through
// schedule:run, and their failures reach the given logger.
func TestRunScheduleExecutesTaskAndLogsFailure(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	ran := false
	app, err := NewApp(logger, func(*routing.Router) {}, func(_ context.Context, s *schedule.Schedule) {
		s.Call("boom-task", func(context.Context) error {
			ran = true
			return errors.New("scheduled boom")
		}).EveryMinute()
	})
	if err != nil {
		t.Fatalf("NewApp: %v", err)
	}
	if err := app.RunSchedule(context.Background()); err == nil {
		t.Fatal("RunSchedule should report the failed task")
	}
	if !ran {
		t.Fatal("the scheduled task did not run")
	}
	if !strings.Contains(logs.String(), "scheduled boom") {
		t.Fatalf("scheduled failure missing from logger: %q", logs.String())
	}
}

// Middleware given to New runs before routing, so it also answers requests
// for paths no route matches.
func TestMiddlewareRunsBeforeRoutingOnEveryPath(t *testing.T) {
	deny := web.MiddlewareFunc(func(r *web.Request, next web.Next) *web.Response {
		return web.Abort(http.StatusForbidden)
	})
	handler, err := New(slog.Default(), func(route *routing.Router) {
		route.Get("/api/items/{id}", func(*web.Request) *web.Response { return web.Text("ok") })
	}, deny)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	for _, target := range []string{"/api/items/1", "/nope"} {
		if rec := serve(handler, http.MethodGet, target); rec.Code != http.StatusForbidden {
			t.Fatalf("GET %s = %d, want the middleware's 403", target, rec.Code)
		}
	}
}
