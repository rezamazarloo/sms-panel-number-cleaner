package tests

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHealth(t *testing.T) {
	h := testHandler(1)
	for _, token := range []string{"", "invalid"} {
		r := httptest.NewRequest("GET", healthPath, nil)
		if token != "" {
			r.AddCookie(&http.Cookie{Name: accessCookie, Value: token})
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusOK || w.Header().Get("WWW-Authenticate") != "" ||
			w.Header().Get("Content-Type") != "application/json" || strings.TrimSpace(w.Body.String()) != `{"status":"ok"}` {
			t.Fatalf("unexpected health response: %d %v %s", w.Code, w.Header(), w.Body)
		}
	}
	perform(t, h, httptest.NewRequest("POST", healthPath, nil), http.StatusMethodNotAllowed)
}

type probeWriter struct {
	http.ResponseWriter
	probe func()
}

func (w probeWriter) Write(data []byte) (int, error) {
	w.probe()
	return w.ResponseWriter.Write(data)
}

func TestHealthWhileBusy(t *testing.T) {
	h := testHandler(1)
	file := part{"valid.txt", "09373664099"}
	// Probe during the first response, while its handler still owns the only slot.
	probed := false
	w := probeWriter{httptest.NewRecorder(), func() {
		perform(t, h, request(t, textPath, file), http.StatusTooManyRequests)
		perform(t, h, httptest.NewRequest("GET", healthPath, nil), http.StatusOK)
		probed = true
	}}
	h.ServeHTTP(w, request(t, cleanPath, file))
	if !probed {
		t.Fatal("response was never written")
	}
}
