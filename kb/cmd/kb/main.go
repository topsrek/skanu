// Befehl kb startet den Wissensbasis-Dienst von skanu.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"skanu/kb/internal/kb"
)

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func main() {
	addr := env("KB_ADDR", "127.0.0.1:8081")
	dataDir := env("KB_DATA", "./data/kb")

	store, err := kb.Open(dataDir)
	if err != nil {
		log.Fatalf("Wissensbasis lässt sich nicht öffnen: %v", err)
	}
	srv := &kb.Server{
		Store:      store,
		TokenRead:  env("KB_TOKEN_READ", "dev-read"),
		TokenWrite: env("KB_TOKEN_WRITE", "dev-write"),
	}
	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	done := make(chan error, 1)
	go func() { done <- httpSrv.ListenAndServe() }()
	log.Printf("kb hört auf %s, Daten in %s", addr, dataDir)

	select {
	case err := <-done:
		store.Close()
		log.Fatalf("Server beendet: %v", err)
	case <-ctx.Done():
	}
	log.Printf("kb fährt herunter")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpSrv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Printf("Herunterfahren: %v", err)
	}
	if err := store.Close(); err != nil {
		log.Printf("Datenbank schließen: %v", err)
	}
}
