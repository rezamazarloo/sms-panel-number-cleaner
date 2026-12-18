package server

import (
	"context"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"log"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"time"

	"number-cleaner/internal/cleaner"
	"number-cleaner/internal/config"
)

const (
	maxFiles          = 10
	apiPrefix         = "/number-api"
	HealthPath        = apiPrefix + "/health"
	cleanPath         = apiPrefix + "/clean"
	textPath          = cleanPath + "/txt"
	multipartOverhead = 1 << 20
)

type service struct {
	accessLog    *slog.Logger
	publicKey    *rsa.PublicKey
	maxFileBytes int64
	slots        chan struct{}
}

func (s *service) maxBodyBytes() int64 {
	// Allow every file to reach its limit, with separate room for boundaries and headers.
	return maxFiles*s.maxFileBytes + multipartOverhead
}

func New(cfg config.Config, accessLog *slog.Logger) http.Handler {
	s := &service{
		accessLog:    accessLog,
		publicKey:    cfg.PublicKey,
		maxFileBytes: cfg.MaxFileBytes,
		slots:        make(chan struct{}, cfg.MaxConcurrent),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+HealthPath, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"ok"}` + "\n"))
	})
	mux.HandleFunc("POST "+cleanPath, s.protect(s.process))
	mux.HandleFunc("POST "+textPath, s.protect(s.process))
	logged := s.logRequests(withUploadCORS(mux, cfg.AllowedOrigins))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		// MaxBytesReader needs the original server writer to flag oversized requests.
		r.Body = http.MaxBytesReader(w, r.Body, s.maxBodyBytes())
		logged.ServeHTTP(w, r)
	})
}

func failure(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": message})
}

func (s *service) process(w http.ResponseWriter, r *http.Request) {
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		w.Header().Set("Retry-After", "5")
		failure(w, http.StatusTooManyRequests, "all processing slots are busy")
		return
	}
	if r.ContentLength > s.maxBodyBytes() {
		failure(w, http.StatusRequestEntityTooLarge, cleaner.ErrLimit.Error())
		return
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/form-data" {
		failure(w, http.StatusUnsupportedMediaType, "expected multipart/form-data")
		return
	}
	dir, err := os.MkdirTemp("", "number-cleaner-")
	if err != nil {
		failure(w, http.StatusInternalServerError, "temporary storage unavailable")
		return
	}
	defer func() {
		if os.RemoveAll(dir) != nil {
			log.Print("failed to remove temporary request files")
		}
	}()
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()
	format := cleaner.JSON
	if r.URL.Path == textPath {
		format = cleaner.Text
	}
	b := cleaner.NewBatch(ctx, dir, format)
	defer b.Close()
	if err := loadUploads(r, dir, s.maxFileBytes, b); err != nil {
		var tooLarge *http.MaxBytesError
		switch {
		case errors.Is(err, errFileSize):
			failure(w, http.StatusRequestEntityTooLarge, errFileSize.Error())
		case errors.As(err, &tooLarge), errors.Is(err, cleaner.ErrLimit), errors.Is(err, multipart.ErrMessageTooLarge):
			failure(w, http.StatusRequestEntityTooLarge, cleaner.ErrLimit.Error())
		case errors.Is(err, errUpload):
			failure(w, http.StatusBadRequest, errUpload.Error())
		case errors.Is(err, errExtension):
			failure(w, http.StatusUnsupportedMediaType, errExtension.Error())
		case errors.Is(err, cleaner.ErrFormat):
			failure(w, http.StatusUnprocessableEntity, cleaner.ErrFormat.Error())
		case errors.Is(err, context.DeadlineExceeded):
			failure(w, http.StatusRequestTimeout, "processing deadline exceeded")
		case errors.Is(err, context.Canceled):
			return
		default:
			log.Print("request processing failed")
			failure(w, http.StatusInternalServerError, "unable to process upload")
		}
		return
	}
	if format == cleaner.Text {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="valid-numbers.txt"`)
	} else {
		w.Header().Set("Content-Type", "application/json")
	}
	if err := b.Write(w); err != nil {
		// Abort the HTTP body. Appending a JSON error would corrupt the result.
		panic(http.ErrAbortHandler)
	}
}
