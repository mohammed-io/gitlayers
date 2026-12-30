package framework

import (
	"log/slog"
	"net/http"
	"testing"
	"time"

	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// Routes that run an AI tool answer only when it finishes, so the framework
// must not cut a slow handler off (Laravel's default is a 503 after 30s).
func TestSlowRouteIsNotCutOff(t *testing.T) {
	if testing.Short() {
		t.Skip("sleeps past Laravel's 30s default")
	}
	t.Parallel()
	handler, err := New(slog.Default(), func(route *routing.Router) {
		route.Post("/api/slow", func(*web.Request) *web.Response {
			time.Sleep(31 * time.Second)
			return web.Text("done")
		})
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if rec := serve(handler, http.MethodPost, "/api/slow"); rec.Code != http.StatusOK {
		t.Fatalf("slow route = %d %q, want 200", rec.Code, rec.Body.String())
	}
}
