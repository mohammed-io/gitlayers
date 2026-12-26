package server

import (
	"bytes"
	"encoding/json"
	"net/http"

	"go.laravel.com/web"
)

// jsonResponse is the JSON answer every API handler returns. It encodes with
// encoding/json exactly as the net/http handlers did (HTML escaping on, a
// trailing newline), so API bodies stay byte-identical; web.JSON would
// marshal differently.
func jsonResponse(status int, value any) *web.Response {
	var buf bytes.Buffer
	_ = json.NewEncoder(&buf).Encode(value)
	return &web.Response{
		Status: status,
		Header: http.Header{"Content-Type": {"application/json"}},
		Body:   buf.Bytes(),
	}
}

// errorResponse is the `{"error": "..."}` body every API error carries.
func errorResponse(status int, err error) *web.Response {
	return jsonResponse(status, map[string]string{"error": err.Error()})
}

// writeResponse writes a Laravel response to a net/http writer. Only the
// streaming handlers need it: their connection stays net/http, and their
// failure answers are built as *web.Response by the shared lookups.
func writeResponse(w http.ResponseWriter, res *web.Response) {
	for key, values := range res.Header {
		w.Header()[key] = values
	}
	w.WriteHeader(res.Status)
	_, _ = w.Write(res.Body)
}

// textResponse is the plain-text answer http.Error wrote: the message, a
// newline, and the nosniff header.
func textResponse(status int, message string) *web.Response {
	return &web.Response{
		Status: status,
		Header: http.Header{
			"Content-Type":           {"text/plain; charset=utf-8"},
			"X-Content-Type-Options": {"nosniff"},
		},
		Body: []byte(message + "\n"),
	}
}
