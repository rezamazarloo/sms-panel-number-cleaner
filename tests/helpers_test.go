package tests

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"number-cleaner/internal/config"
	"number-cleaner/internal/server"
)

const (
	healthPath = "/number-api/health"
	cleanPath  = "/number-api/clean"
	textPath   = "/number-api/clean/txt"
)

func testConfig(limit int) config.Config {
	return config.Config{
		PublicKey:     &testKey.PublicKey,
		MaxFileBytes:  5 << 20,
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
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for _, f := range files {
		field, err := writer.CreateFormFile("file", f.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(field, f.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, path, &body)
	r.Header.Set("Content-Type", writer.FormDataContentType())
	r.Header.Set("Authorization", "Bearer "+testToken)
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
