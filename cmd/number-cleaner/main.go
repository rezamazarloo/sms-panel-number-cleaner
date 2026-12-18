package main

import (
	"context"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // The scratch image has no system zoneinfo.

	"number-cleaner/internal/config"
	"number-cleaner/internal/server"
)

const listenAddr = ":8085"

func main() {
	if len(os.Args) == 2 && os.Args[1] == "healthcheck" {
		healthcheck()
		return
	}
	// Both the standard logger and slog use local time.
	tehran, err := time.LoadLocation("Asia/Tehran")
	if err != nil {
		log.Fatal(err)
	}
	time.Local = tehran

	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	srv := &http.Server{
		Addr:              listenAddr,
		Handler:           server.New(cfg, slog.New(slog.NewTextHandler(os.Stdout, nil))),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       2 * time.Minute,
		WriteTimeout:      6 * time.Minute,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- srv.ListenAndServe() }()
	select {
	case err := <-done:
		log.Fatal(err)
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		if err := srv.Shutdown(shutdown); err != nil {
			log.Print("shutdown deadline exceeded")
			srv.Close()
		}
	}
}

func healthcheck() {
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://127.0.0.1" + listenAddr + server.HealthPath)
	if err != nil {
		os.Exit(1)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		os.Exit(1)
	}
}
