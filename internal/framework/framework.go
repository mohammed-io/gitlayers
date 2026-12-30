// Package framework serves letsreview's HTTP routes through Laravel for Go.
//
// Laravel's router matches requests and calls each registered net/http
// handler directly. The application adds no middleware of its own: the
// security guards (Host/Origin pinning, panic recovery) stay in package
// server and wrap this handler, so responses keep the headers and bodies
// the handlers write.
package framework

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/console"
	"go.laravel.com/routing"
	"go.laravel.com/schedule"
	"go.laravel.com/web"
)

// Routes registers the application's routes on route.
type Routes func(route *routing.Router)

// Scheduled registers the application's scheduled tasks with Laravel's
// scheduler.
type Scheduled func(ctx context.Context, s *schedule.Schedule)

// App is the Laravel application that serves letsreview's routes and owns its
// schedule.
type App struct {
	app     *laravel.App
	handler http.Handler
}

// Handler returns the application's HTTP handler.
func (a *App) Handler() http.Handler { return a.handler }

// RunSchedule runs the scheduled tasks due in the current minute through
// Laravel's schedule:run command, logging failures through the application's
// logger.
func (a *App) RunSchedule(ctx context.Context) error {
	return a.app.Call(ctx, console.New(nil, io.Discard, io.Discard), "schedule:run")
}

// unlimited lifts Laravel's request size and count limits (2 MiB bodies by
// default). The handlers bound their own bodies where they need to, as they
// did under net/http, so a limit here would only cut large requests short.
var unlimited = web.Limits{Body: web.NoLimit, Uploads: web.NoLimit, Fields: web.NoLimit, Files: web.NoLimit}

// New builds the application's http.Handler with routes registered through
// Laravel's router. Route patterns use net/http's ServeMux syntax, so
// method-prefixed and {wildcard...} patterns mean what they did before.
//
// The environment is supplied in code, not read from a .env file, so a
// project's own .env never configures the review server.
// New builds the application. middleware runs on every request before
// routing, in order, so a check placed here also covers unmatched paths.
func New(logger *slog.Logger, routes Routes, middleware ...web.Middleware) (http.Handler, error) {
	app, err := NewApp(logger, routes, nil, middleware...)
	if err != nil {
		return nil, err
	}
	return app.Handler(), nil
}

// NewApp builds the Laravel application with routes registered through
// Laravel's router and scheduled tasks registered through Laravel's scheduler.
func NewApp(logger *slog.Logger, routes Routes, scheduled Scheduled, middleware ...web.Middleware) (*App, error) {
	app, err := laravel.New(laravel.Options{
		// The application logs through the process logger, so framework
		// entries share its handler (stderr, level, JSON) and carry the
		// request attributes web.LogHandler adds.
		Logger: slog.New(web.LogHandler(logger.Handler())),
		Env: config.NewEnv(map[string]string{
			"APP_ENV":   "production",
			"APP_DEBUG": "false",
			"APP_KEY":   "",
			"LOG_LEVEL": "error",
		}),
		Routes: laravel.Routes{
			Bare: func(route *routing.Router, _ *config.Config) {
				// No route timeout either (Laravel's default is a 503 after
				// 30s): some actions answer only when an AI tool finishes.
				routes(route.Limits(unlimited).Timeout(0))
			},
		},
		Middleware: func(m *laravel.Middleware, _ *config.Config) {
			// Laravel's global stack adds CORS, security and input-cleaning
			// behavior to every request. The server supplies its own
			// checks, so the stack is emptied.
			m.Global = web.Stack{}
			m.Global.Append(middleware...)
		},
		Schedule: scheduled,
		Errors: web.Errors{
			Respond: plainStatusBodies,
		},
	})
	if err != nil {
		return nil, err
	}
	return &App{app: app, handler: app}, nil
}

// plainStatusBodies keeps the framework's unmatched-route answers in the
// plain-text form net/http's ServeMux writes, so a wrong path or method
// looks the same as it did before the router moved to Laravel.
func plainStatusBodies(r *web.Request, res *web.Response, _ error) *web.Response {
	switch {
	case res.Status == http.StatusNotFound && !strings.HasPrefix(r.URL.Path, "/api/"):
		return plainText(res, "404 page not found\n")
	case res.Status == http.StatusNotFound:
		return jsonError(res, http.StatusNotFound, "not found")
	case res.Status == http.StatusMethodNotAllowed:
		return plainText(res, "Method Not Allowed\n")
	case res.Status == http.StatusInternalServerError && strings.HasPrefix(r.URL.Path, "/api/"):
		// A panicking API handler answers with the JSON error the UI renders.
		return jsonError(res, http.StatusInternalServerError, "internal server error")
	default:
		return res
	}
}

// jsonError replaces res with the `{"error": message}` body every API error
// carries, encoded as the server's own handlers encode it.
func jsonError(res *web.Response, status int, message string) *web.Response {
	body, _ := json.Marshal(map[string]string{"error": message})
	res.Status = status
	res.Header = http.Header{"Content-Type": {"application/json"}}
	res.Body = append(body, '\n')
	return res
}

// plainText replaces res's body with body as text/plain, keeping the Allow
// header a 405 response carries.
func plainText(res *web.Response, body string) *web.Response {
	header := http.Header{}
	header.Set("Content-Type", "text/plain; charset=utf-8")
	header.Set("X-Content-Type-Options", "nosniff")
	for _, allow := range res.Header.Values("Allow") {
		header.Add("Allow", allow)
	}
	res.Header = header
	res.Body = []byte(body)
	return res
}
