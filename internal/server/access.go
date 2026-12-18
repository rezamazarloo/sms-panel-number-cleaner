package server

import (
	"net/http"
	"net/netip"
	"time"
)

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 && (code >= 200 || code == http.StatusSwitchingProtocols) {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(data)
}

func (s *service) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		out := &statusWriter{ResponseWriter: w}
		completed := false
		defer func() {
			remote, _ := netip.ParseAddrPort(r.RemoteAddr)
			peer := remote.Addr().Unmap()
			logger := s.accessLog
			if r.Method == http.MethodGet && r.URL.Path == HealthPath {
				logger = logger.With("healthcheck", true)
			}
			// A streaming failure may abort the handler after sending a 200.
			if !completed || r.Context().Err() != nil {
				logger = logger.With("aborted", true)
			} else if out.status == 0 {
				out.status = http.StatusOK
			}
			logger.Info("request", "method", r.Method, "path", r.URL.EscapedPath(),
				"status", out.status, "peer_ip", peer,
				"duration", time.Since(start))
		}()
		next.ServeHTTP(out, r)
		completed = true
	})
}
