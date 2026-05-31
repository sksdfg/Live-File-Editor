// main.go
//
// Entry point for the collaborative editor backend.
//
// STARTUP SEQUENCE:
// 1. Create FileManager (owns all file state and mutexes)
// 2. Create Hub (owns WebSocket client registry)
// 3. Start Hub.Run() goroutine (event loop for client register/unregister/broadcast)
// 4. Create Server (wires FM + Hub, starts cleanup worker goroutine)
// 5. Register HTTP routes
// 6. Listen and serve
//
// At this point the system has:
//   - 1 hub goroutine (channel-based client map management)
//   - 1 lock cleanup goroutine (ticker-based expiry sweep)
//   - 1 expired-lock broadcast goroutine
//   - N*2 goroutines per connected client (readPump + writePump)

package main

import (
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

	// Ensure all backend logs go to backend/LOGS/logger.txt (append).
	// We open the file here at startup and set the standard logger to write
	// to it so all existing log.Printf calls across the codebase are
	// redirected without further changes.
	logPath := "LOGS/logger.txt"
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		// If opening the file fails, continue and let the logger write to stderr.
		log.Printf("server: unable to open log file %s: %v", logPath, err)
	} else {
		log.SetOutput(f)
		// Keep the file open for the lifetime of the process so logs continue
		// to stream there. Not deferring f.Close() because the server runs
		// indefinitely; the OS will close it on process exit.
	}

	fm := filemanager.New()
	h := hub.New()
	go h.Run() // Hub MUST run before any clients connect.

	srv := handlers.New(h, fm)

	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)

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
