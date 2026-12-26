package server

import (
	"net/http"

	"go.laravel.com/routing"
)

// router is the registration surface the server's routes use. It has the
// same methods as *http.ServeMux, so each route reads as it always did.
type router interface {
	HandleFunc(pattern string, handler http.HandlerFunc)
	Handle(pattern string, handler http.Handler)
}

// routeTable registers handlers on a Laravel router. Each handler is wrapped
// in withRecover so a panic in an /api/* handler still becomes a JSON 500.
type routeTable struct {
	route *routing.Router
}

func (t routeTable) HandleFunc(pattern string, handler http.HandlerFunc) {
	t.Handle(pattern, handler)
}

func (t routeTable) Handle(pattern string, handler http.Handler) {
	t.route.Handle(pattern, withRecover(handler))
}
