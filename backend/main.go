package main

import (
	"io"
	"log"
	"net/http"
	"os"

	"collab-editor/filemanager"
	"collab-editor/handlers"
	"collab-editor/hub"
)

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	// Write logs to BOTH the log file AND stderr so crashes are always visible
	// in the terminal, even when the log file is open.
	logPath := "LOGS/logger.txt"
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		log.Printf("server: unable to open log file %s: %v", logPath, err)
	} else {
		// Tee: every log line goes to both the file and stderr.
		log.SetOutput(io.MultiWriter(f, os.Stderr))
	}

	fm := filemanager.New()
	h := hub.New()
	go h.Run() // Hub MUST run before any clients connect.

	srv := handlers.New(h, fm)

	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)

	// ── Optional startup merge (non-fatal) ────────────────────────────────────
	// If the exported tag file doesn't exist yet, just log and move on —
	// don't crash the server on startup.
	filePath, errInFilePath := filemanager.FindFile("1", "v1.0")
	if errInFilePath != nil {
		log.Printf("server: FindFile skipped: %v", errInFilePath)
	} else {
		if mergeErr := filemanager.MergeFiles(filePath, "LOGS/test.txt"); mergeErr != nil {
			log.Printf("server: MergeFiles failed: %v", mergeErr)
		}
	}

	// CORS middleware — allow the Vite dev server.
	handler := corsMiddleware(mux)

	addr := ":" + port
	log.Printf("server: listening on %s", addr)
	if err := http.ListenAndServe(addr, handler); err != nil {
		log.Fatalf("server: fatal: %v", err)
	}
}

// corsMiddleware adds CORS headers for development.
// In production, replace with a strict origin allowlist.
func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
