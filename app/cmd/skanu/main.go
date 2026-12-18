// Command skanu is the app: API, live events, workflow engine, agents, log,
// export and the web files. The knowledge base runs as its own service (kb/).
package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"skanu/app/internal/agent"
	"skanu/app/internal/audit"
	"skanu/app/internal/core"
	"skanu/app/internal/demo"
	"skanu/app/internal/events"
	"skanu/app/internal/export"
	"skanu/app/internal/httpapi"
	"skanu/app/internal/kbclient"
	"skanu/app/internal/reprocess"
	"skanu/app/internal/settings"
	"skanu/app/internal/store"
	"skanu/app/internal/workflow"
)

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

// loadDotEnv reads KEY=VALUE lines from .env in the working directory or its
// parent. Variables that are already set keep their value.
func loadDotEnv() {
	for _, p := range []string{".env", filepath.Join("..", ".env")} {
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			line := strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\ufeff"))
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			line = strings.TrimPrefix(line, "export ")
			k, v, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			k, v = strings.TrimSpace(k), strings.Trim(strings.TrimSpace(v), `"'`)
			if _, set := os.LookupEnv(k); !set && k != "" {
				os.Setenv(k, v)
			}
		}
		f.Close()
		log.Printf("Umgebung aus %s geladen", p)
		return
	}
}

func baseURL(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "http://127.0.0.1:8080"
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}

func randomSecret() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		log.Fatalf("Zufallswert: %v", err)
	}
	return hex.EncodeToString(b)
}

func main() {
	health := flag.Bool("healthcheck", false, "GET /api/health on 127.0.0.1 and exit 0 on HTTP 200")
	flag.Parse()
	if *health {
		os.Exit(probeLocal(env("SKANU_ADDR", ":8080"), "/api/health"))
	}

	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	loadDotEnv()

	authUser := os.Getenv("SKANU_AUTH_USER")
	authPass := os.Getenv("SKANU_AUTH_PASS")
	if (authUser == "") != (authPass == "") {
		log.Fatalf("Unvollständige Anmeldungskonfiguration: SKANU_AUTH_USER und SKANU_AUTH_PASS müssen entweder beide gesetzt oder beide leer sein.")
	}

	addr := env("SKANU_ADDR", ":8080")
	dataDir := env("SKANU_DATA", filepath.Join("data", "app"))
	webDir := env("SKANU_WEB_DIR", filepath.Join("web", "dist"))

	db, err := store.Open(dataDir)
	if err != nil {
		log.Fatalf("app.db lässt sich nicht öffnen: %v", err)
	}
	defer db.Close()

	bus := events.New()
	logger, err := audit.New(db, bus)
	if err != nil {
		log.Fatalf("Protokoll: %v", err)
	}
	blobs, err := store.NewBlobs(db, filepath.Join(dataDir, "blobs"))
	if err != nil {
		log.Fatalf("Zwischenablage: %v", err)
	}
	set, err := settings.New(db)
	if err != nil {
		log.Fatalf("Einstellungen: %v", err)
	}
	kb := kbclient.New(env("SKANU_KB_URL", "http://127.0.0.1:8081"), env("SKANU_KB_TOKEN_READ", "dev-read"), env("SKANU_KB_TOKEN_WRITE", "dev-write"))

	deps := core.Deps{DB: db, Log: logger, Bus: bus, Blobs: blobs, KB: kb, Settings: set, BaseURL: env("SKANU_BASE_URL", baseURL(addr)), InternalSecret: randomSecret()}

	mux := http.NewServeMux()
	wf, err := workflow.New(mux, deps)
	if err != nil {
		log.Fatalf("Workflows: %v", err)
	}
	demo.Register(mux, demo.Deps{
		Blobs: blobs,
		KB:    kb,
		Start: func(ctx context.Context, fileRef, mime, fileName, docType string) (demo.Started, error) {
			run, err := wf.StartScan(ctx, fileRef, mime, fileName, docType, "", "")
			if err != nil {
				return demo.Started{}, err
			}
			return demo.Started{ID: run.ID, FileName: run.FileName, Status: run.Status}, nil
		},
	})
	if err := agent.Register(mux, deps); err != nil {
		log.Fatalf("Agenten: %v", err)
	}
	if err := export.Register(mux, deps); err != nil {
		log.Fatalf("Export: %v", err)
	}
	api := &httpapi.API{Log: logger, Bus: bus, Blobs: blobs, KB: kb, Settings: set, WebDir: webDir}
	api.Register(mux)

	srv := &http.Server{Addr: addr, Handler: httpapi.Recover(httpapi.BasicAuth(authUser, authPass, deps.InternalSecret, mux)), ReadHeaderTimeout: 10 * time.Second}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if _, err := reprocess.Register(mux, deps, reprocess.Options{
		Start: func(ctx context.Context, docID, fileRef, mime, fileName, docType, abteilung, mitarbeiter string) (string, error) {
			run, err := wf.StartRescan(ctx, docID, fileRef, mime, fileName, docType, abteilung, mitarbeiter)
			if err != nil {
				return "", err
			}
			return run.ID, nil
		},
	}, ctx); err != nil {
		log.Fatalf("Neu-Erfassung: %v", err)
	}

	go func() {
		// Hold the head of the knowledge base's hash chain in the app's own
		// log: whoever rewrites that chain later no longer matches this entry.
		for i := 0; i < 20; i++ {
			if seq, hash, err := kb.AuditHead(ctx); err == nil {
				api.NoteHead(ctx, seq, hash)
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(3 * time.Second):
			}
		}
		log.Printf("Wissensbasis unter %s nicht erreichbar", kb.BaseURL)
	}()

	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		srv.Shutdown(sctx)
	}()

	log.Printf("skanu hört auf %s (Daten %s, Wissensbasis %s, Oberfläche %s)", addr, dataDir, kb.BaseURL, webDir)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("Server: %v", err)
	}
}

// probeLocal calls this process's health URL. The port comes from addr; the host is always 127.0.0.1.
func probeLocal(addr, path string) int {
	_, port, err := net.SplitHostPort(addr)
	if err != nil || port == "" {
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+net.JoinHostPort("127.0.0.1", port)+path, nil)
	if err != nil {
		return 1
	}
	resp, err := (&http.Client{Timeout: 3 * time.Second}).Do(req)
	if err != nil {
		return 1
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}
