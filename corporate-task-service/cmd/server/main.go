package main

import (
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"corporate-task-service/internal/service"
	"corporate-task-service/internal/store"
	"corporate-task-service/internal/transport"
)

func main() {
	dsn := os.Getenv("SQLITE_DSN")
	if dsn == "" {
		dsn = "task-service.db"
	}

	st, err := store.NewSQLiteStore(dsn)
	if err != nil {
		log.Fatalf("init sqlite store: %v", err)
	}
	defer func() {
		_ = st.Close()
	}()

	svc := service.New(st, []byte("change-me-in-production"))
	apiHandler := transport.NewHTTPHandler(svc)
	handler := newRootHandler(apiHandler)

	server := &http.Server{
		Addr:              ":8080",
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}

	log.Printf("corporate-task-service is running on :8080 (sqlite: %s)", dsn)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("server failed: %v", err)
	}
}

func newRootHandler(apiHandler http.Handler) http.Handler {
	webDir := "web"
	fileServer := http.FileServer(http.Dir(webDir))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" || len(r.URL.Path) >= len("/api/") && r.URL.Path[:len("/api/")] == "/api/" {
			apiHandler.ServeHTTP(w, r)
			return
		}

		path := filepath.Clean(r.URL.Path)
		if path == "." || path == "/" {
			http.ServeFile(w, r, filepath.Join(webDir, "index.html"))
			return
		}

		fullPath := filepath.Join(webDir, path)
		if info, err := os.Stat(fullPath); err == nil && !info.IsDir() {
			fileServer.ServeHTTP(w, r)
			return
		}

		http.ServeFile(w, r, filepath.Join(webDir, "index.html"))
	})
}

