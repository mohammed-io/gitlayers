package server

import (
	"net/http"
	"net/http/httptest"

	"go.laravel.com/web"
)

// callHandler runs one Laravel handler on req and records the answer the way
// the framework writes it.
func callHandler(h web.Handler, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	writeResponse(rec, h(web.NewRequest(req)))
	return rec
}

// asHTTP serves a Laravel handler as a net/http handler, for wrapping it in
// the request guards.
func asHTTP(h web.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeResponse(w, h(web.NewRequest(r)))
	})
}
