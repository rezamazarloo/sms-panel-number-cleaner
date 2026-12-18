package tests

import (
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"number-cleaner/internal/config"
	"number-cleaner/internal/server"
)

const (
	accessCookie = "sms_panel_access"
	healthPath   = "/number-api/health"
	cleanPath    = "/number-api/clean"
	textPath     = "/number-api/clean/txt"
)

func testConfig(limit int) config.Config {
	return config.Config{
		PublicKey:     &testKey.PublicKey,
		MaxFileBytes:  30 << 20,
		MaxConcurrent: limit,
	}
}

func testHandler(limit int) http.Handler {
	return server.New(testConfig(limit), slog.New(slog.DiscardHandler))
}

type counts struct {
	Records, Invalid, Valid, Duplicates, Unique, Mobiles, Phones int
}

type cleanResult struct {
	Counts                   counts
	Mobiles, Phones, Invalid []string
}

func clean(t *testing.T, h http.Handler, files ...part) cleanResult {
	t.Helper()
	data := perform(t, h, request(t, cleanPath, files...), http.StatusOK)
	var got cleanResult
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.Invalid == nil || len(got.Invalid) != got.Counts.Invalid {
		t.Fatalf("invalid list missing or inconsistent with count %d", got.Counts.Invalid)
	}
	return got
}

type part struct {
	name string
	data string
}

func request(t *testing.T, path string, files ...part) *http.Request {
	t.Helper()
	// Stream fixtures between multipart headers to avoid copying large files
	// into a second request-sized buffer.
	var headers strings.Builder
	writer := multipart.NewWriter(&headers)
	var body []io.Reader
	var size int64
	for _, f := range files {
		if _, err := writer.CreateFormFile("file", f.name); err != nil {
			t.Fatal(err)
		}
		body = append(body, strings.NewReader(headers.String()), strings.NewReader(f.data))
		size += int64(headers.Len() + len(f.data))
		headers.Reset()
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	body = append(body, strings.NewReader(headers.String()))
	r := httptest.NewRequest(http.MethodPost, path, io.MultiReader(body...))
	r.ContentLength = size + int64(headers.Len())
	r.Header.Set("Content-Type", writer.FormDataContentType())
	r.AddCookie(&http.Cookie{Name: accessCookie, Value: testToken})
	return r
}

func perform(t *testing.T, h http.Handler, r *http.Request, status int) []byte {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != status {
		t.Fatalf("%s: got %d, want %d", r.URL.Path, w.Code, status)
	}
	return w.Body.Bytes()
}
