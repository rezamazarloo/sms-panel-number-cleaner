package tests

import (
	"bytes"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"number-cleaner/internal/server"
)

func TestAccessLog(t *testing.T) {
	var logs bytes.Buffer
	h := server.New(testConfig(1), slog.New(slog.NewTextHandler(&logs, nil)))
	file := part{"private.txt", "09120000000"}
	for _, tc := range []struct {
		r      *http.Request
		status int
	}{
		{request(t, "/clean?key=private-query", file), 200},
		{request(t, "/clean/txt", file), 200},
		{request(t, "/clean"), 400},
		{httptest.NewRequest("POST", "/clean", nil), 401},
		{httptest.NewRequest("POST", "/missing", nil), 404},
		{httptest.NewRequest("GET", "/clean", nil), 405},
	} {
		logs.Reset()
		r := tc.r
		r.RemoteAddr = "[::ffff:172.20.0.6]:12345"
		r.Header.Set("X-Forwarded-For", "192.0.2.1")
		perform(t, h, r, tc.status)
		line := logs.String()
		fields := fmt.Sprintf("method=%s path=%s status=%d peer_ip=172.20.0.6 duration=", r.Method, r.URL.Path, tc.status)
		if strings.Count(line, "\n") != 1 || !strings.Contains(line, fields) {
			t.Errorf("unexpected access log %q", line)
		}
		for _, secret := range []string{testToken, file.name, file.data, "private-query", "192.0.2.1", "healthcheck", "aborted"} {
			if strings.Contains(line, secret) {
				t.Errorf("unexpected value %q in access log", secret)
			}
		}
	}
}

func TestHealthcheckLog(t *testing.T) {
	var logs bytes.Buffer
	h := server.New(testConfig(1), slog.New(slog.NewTextHandler(&logs, nil)))
	r := httptest.NewRequest("GET", "/health", nil)
	perform(t, h, r, 200)
	if !strings.Contains(logs.String(), "healthcheck=true") {
		t.Errorf("unmarked health check: %q", logs.String())
	}
}

type failedWriter struct{ http.ResponseWriter }

func (failedWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestAbortedResponseLog(t *testing.T) {
	var logs bytes.Buffer
	h := server.New(testConfig(1), slog.New(slog.NewTextHandler(&logs, nil)))
	defer func() {
		if recover() != http.ErrAbortHandler || !strings.Contains(logs.String(), "aborted=true") ||
			!strings.Contains(logs.String(), "status=200") {
			t.Errorf("lost response abort or incorrect log: %q", logs.String())
		}
	}()
	h.ServeHTTP(failedWriter{httptest.NewRecorder()}, request(t, "/clean", part{"x.txt", "bad"}))
}
