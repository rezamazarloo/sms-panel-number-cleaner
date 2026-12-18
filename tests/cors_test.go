package tests

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"number-cleaner/internal/server"
)

const frontendOrigin = "http://localhost:3000"

func corsHandler() http.Handler {
	cfg := testConfig(1)
	cfg.AllowedOrigins = []string{"https://panel.example.com", frontendOrigin}
	return server.New(cfg, slog.New(slog.DiscardHandler))
}

func checkCredentialedCORS(t *testing.T, w *httptest.ResponseRecorder, status int) {
	t.Helper()
	h := w.Result().Header
	if w.Code != status || h.Get("Access-Control-Allow-Origin") != frontendOrigin ||
		h.Get("Access-Control-Allow-Credentials") != "true" || h.Get("Vary") != "Origin" {
		t.Fatalf("expected credentialed CORS with status %d, got %d %v", status, w.Code, h)
	}
}

func TestUploadPreflight(t *testing.T) {
	h := corsHandler()
	const headers = "content-type, x-csrftoken, x-custom-header"
	for _, path := range []string{cleanPath, textPath} {
		r := httptest.NewRequest(http.MethodOptions, path, nil)
		r.Header.Set("Origin", frontendOrigin)
		r.Header.Set("Access-Control-Request-Method", http.MethodPost)
		r.Header.Set("Access-Control-Request-Headers", headers)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		checkCredentialedCORS(t, w, http.StatusNoContent)
		if w.Body.Len() != 0 || w.Header().Get("Access-Control-Allow-Methods") != "POST" ||
			w.Header().Get("Access-Control-Allow-Headers") != headers {
			t.Fatalf("%s: unexpected preflight response %v", path, w.Header())
		}
	}
}

func TestUploadCORSRestrictions(t *testing.T) {
	h := corsHandler()
	for _, tc := range []struct {
		origin, method string
	}{
		{"http://localhost:3001", "POST"},
		{"https://localhost:3000", "POST"},
		{"http://localhost:3000.example.com", "POST"},
		{frontendOrigin, "DELETE"},
	} {
		r := httptest.NewRequest(http.MethodOptions, cleanPath, nil)
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("Access-Control-Request-Method", tc.method)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusForbidden || w.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("unexpected preflight for %+v: %d %v", tc, w.Code, w.Header())
		}
	}
	r := httptest.NewRequest(http.MethodPost, cleanPath, nil)
	r.Header.Set("Origin", "http://localhost:3001")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized || w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("unexpected cross-origin response: %d %v", w.Code, w.Header())
	}
}

func TestUploadCORSResponses(t *testing.T) {
	h := corsHandler()
	for _, path := range []string{cleanPath, textPath} {
		r := httptest.NewRequest(http.MethodPost, path, nil)
		r.Header.Set("Origin", frontendOrigin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		checkCredentialedCORS(t, w, http.StatusUnauthorized)

		r = request(t, path, part{"ok.txt", "09120000000"})
		r.Header.Set("Origin", frontendOrigin)
		w = httptest.NewRecorder()
		busy := httptest.NewRecorder()
		h.ServeHTTP(probeWriter{w, func() {
			// The first upload still owns the only processing slot.
			retry := request(t, path, part{"ok.txt", "09120000000"})
			retry.Header.Set("Origin", frontendOrigin)
			h.ServeHTTP(busy, retry)
		}}, r)
		checkCredentialedCORS(t, w, http.StatusOK)
		checkCredentialedCORS(t, busy, http.StatusTooManyRequests)
		if busy.Result().Header.Get("Access-Control-Expose-Headers") != "Retry-After" || busy.Result().Header.Get("Retry-After") != "5" {
			t.Fatalf("%s: missing retry delay or exposure: %v", path, busy.Result().Header)
		}
	}
}
