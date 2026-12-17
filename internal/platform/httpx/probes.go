package httpx

import (
	"context"
	"net/http"
	"time"
)

func Probes(ping func(context.Context) error, timeout time.Duration) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/healthz":
			r.Pattern = "/healthz"
		case "/readyz":
			r.Pattern = "/readyz"
		default:
			WriteError(w, r, &Error{Kind: Missing})
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" {
			w.Header().Set("Allow", "GET, HEAD")
			WriteError(w, r, &Error{Kind: Method})
			return
		}
		code, result := 200, "ok"
		if r.Pattern == "/readyz" {
			ctx, cancel := context.WithTimeout(r.Context(), timeout)
			defer cancel()
			result = "ready"
			if ping(ctx) != nil {
				code, result = 503, "unavailable"
			}
		}
		WriteJSON(w, r, code, map[string]string{"status": result})
	})
}
