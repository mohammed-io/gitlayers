package server

import (
	"net/http"
	"strings"

	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// router is the registration surface the server's routes use.
//
// Handlers are Laravel handlers (func(*web.Request) *web.Response) and are
// registered with HandleFunc. Standard net/http handlers that must own the
// connection (the SSE streams) go through Handle.
type router interface {
	HandleFunc(pattern string, handler web.Handler)
	Handle(pattern string, handler http.Handler)
}

// routeTable registers handlers on a Laravel router. Every handler is wrapped
// in withRecover-style panic handling by the framework's error renderer, which
// turns an /api/* panic into the same JSON 500 the net/http server wrote.
type routeTable struct {
	route *routing.Router
}

// HandleFunc registers a Laravel handler under an "METHOD /path" pattern. The
// method selects the Router verb, so GET keeps answering HEAD as it did.
func (t routeTable) HandleFunc(pattern string, handler web.Handler) {
	method, uri, found := strings.Cut(pattern, " ")
	if !found {
		t.route.Match(nil, pattern, handler)
		return
	}
	switch method {
	case http.MethodGet:
		t.route.Get(uri, handler)
	case http.MethodPost:
		t.route.Post(uri, handler)
	case http.MethodPut:
		t.route.Put(uri, handler)
	case http.MethodPatch:
		t.route.Patch(uri, handler)
	case http.MethodDelete:
		t.route.Delete(uri, handler)
	default:
		t.route.Match([]string{method}, uri, handler)
	}
}

func (t routeTable) Handle(pattern string, handler http.Handler) {
	t.route.Handle(pattern, withRecover(handler))
}
