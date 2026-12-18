package server

import (
	"net/http"
	"slices"
)

func withUploadCORS(next http.Handler, origins []string) http.Handler {
	if len(origins) == 0 {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != cleanPath && r.URL.Path != textPath {
			next.ServeHTTP(w, r)
			return
		}

		h := w.Header()
		h.Add("Vary", "Origin")
		origin := r.Header.Get("Origin")
		allowed := slices.Contains(origins, origin)
		if r.Method == http.MethodOptions {
			h.Add("Vary", "Access-Control-Request-Method, Access-Control-Request-Headers")
			if !allowed || r.Header.Get("Access-Control-Request-Method") != http.MethodPost {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			allowOrigin(h, origin)
			h.Set("Access-Control-Allow-Methods", http.MethodPost)
			for _, value := range r.Header.Values("Access-Control-Request-Headers") {
				h.Add("Access-Control-Allow-Headers", value)
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}

		if allowed {
			allowOrigin(h, origin)
			h.Set("Access-Control-Expose-Headers", "Retry-After")
		}
		next.ServeHTTP(w, r)
	})
}

func allowOrigin(h http.Header, origin string) {
	h.Set("Access-Control-Allow-Origin", origin)
	h.Set("Access-Control-Allow-Credentials", "true")
}
