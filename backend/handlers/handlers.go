// handlers/handlers.go
package handlers

import (
	"collab-editor/filemanager"
	"collab-editor/hub"
	"collab-editor/linecache"
	"collab-editor/models"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin:     func(r *http.Request) bool { return true },
}

type Server struct {
	Hub          *hub.Hub
	FM           *filemanager.FileManager
	expiredLocks chan filemanager.ExpiredLock
}

func New(h *hub.Hub, fm *filemanager.FileManager) *Server {
	s := &Server{
		Hub:          h,
		FM:           fm,
		expiredLocks: make(chan filemanager.ExpiredLock, 64),
	}
	fm.StartLockCleanupWorker(s.expiredLocks)
	go s.handleExpiredLocks()
	return s
}

// handleExpiredLocks consumes the expiry channel.
// If a waiter was auto-promoted it broadcasts LINE_LOCKED (not just LOCK_EXPIRED).
// Either way it also broadcasts LOCK_QUEUE_UPDATE so all clients see the new queue.
func (s *Server) handleExpiredLocks() {
	for el := range s.expiredLocks {
		if el.NextHolder != nil {
			// A waiter was promoted — broadcast LINE_LOCKED.
			s.Hub.BroadcastEvent(el.FileID, nil, models.Event{
				Type:   models.EvtLineLocked,
				FileID: el.FileID,
				Payload: models.PayloadLineLocked{
					LineID:   el.LineID,
					LockedBy: el.NextHolder.UserID,
					Username: el.NextHolder.Username,
				},
			})
		} else {
			// No waiters — just expired.
			s.Hub.BroadcastEvent(el.FileID, nil, models.Event{
				Type:    models.EvtLockExpired,
				FileID:  el.FileID,
				Payload: models.PayloadLockExpired{LineID: el.LineID},
			})
		}
		// Always broadcast the new queue state.
		s.Hub.BroadcastEvent(el.FileID, nil, models.Event{
			Type:   models.EvtLockQueueUpdate,
			FileID: el.FileID,
			Payload: models.PayloadLockQueueUpdate{
				LineID: el.LineID,
				Queue:  el.UpdatedQueue,
			},
		})
		log.Printf("server: lock expired line %d file %s (promoted=%v)", el.LineID, el.FileID, el.NextHolder != nil)
	}
}

// Add this handler
func (s *Server) handleFileUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}

	// Parse multipart form — 50MB max
	if err := r.ParseMultipartForm(50 << 20); err != nil {
		log.Printf("server: upload parse error: %v", err)
		http.Error(w, "file too large", http.StatusBadRequest)
		return
	}

	fileID := r.FormValue("fileId")
	userID := r.FormValue("userId")
	filename := "untitled.txt"

	if fileID == "" || userID == "" {
		log.Printf("server: upload missing fileId or userId")
		http.Error(w, "fileId and userId required", http.StatusBadRequest)
		return
	}

	uploadedFile, header, err := r.FormFile("file")
	if err != nil {
		log.Printf("server: upload missing file field: %v", err)
		http.Error(w, "missing file field", http.StatusBadRequest)
		return
	}
	defer uploadedFile.Close()
	filename = header.Filename

	raw, err := io.ReadAll(uploadedFile)
	if err != nil {
		log.Printf("server: upload read error: %v", err)
		http.Error(w, "read error", http.StatusInternalServerError)
		return
	}

	// Split into lines — preserve blank lines
	lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")

	// Create the in-memory file representation
	_, err = s.FM.CreateFile(fileID, filename, userID, lines)
	if err != nil {
		log.Printf("server: upload create file error: %v", err)
		http.Error(w, "create file error", http.StatusInternalServerError)
		return
	}

	// Persist the original uploaded bytes to disk under uploads/
	uploadsDir := "uploads"
	if err := os.MkdirAll(uploadsDir, 0755); err != nil {
		log.Printf("server: unable to create uploads dir: %v", err)
	} else {
		outPath := filepath.Join(uploadsDir, fmt.Sprintf("%s__%s", fileID, filename))
		if err := os.WriteFile(outPath, raw, 0644); err != nil {
			log.Printf("server: unable to write uploaded file: %v", err)
		} else {
			// Record the on-disk path so tag writes can overwrite the original file
			if err := s.FM.SetFileOnDiskPath(fileID, outPath); err != nil {
				log.Printf("server: unable to set file on-disk path: %v", err)
			}
		}
	}

	log.Printf("server: uploaded file %s to %s by %s (%d lines)", filename, fileID, userID, len(lines))

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"fileId": fileID,
		"name":   filename,
		"lines":  fmt.Sprintf("%d", len(lines)),
	})
}

func (s *Server) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/ws", s.handleWebSocket)
	mux.HandleFunc("/upload", s.handleFileUpload)
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("ok"))
	})
}

// ─────────────────────────────────────────────────────────────────────────────
// WEBSOCKET UPGRADE
// ─────────────────────────────────────────────────────────────────────────────

func (s *Server) handleWebSocket(w http.ResponseWriter, r *http.Request) {
	fileID := r.URL.Query().Get("fileId")
	userID := r.URL.Query().Get("userId")
	username := r.URL.Query().Get("username")

	if fileID == "" || userID == "" || username == "" {
		http.Error(w, "fileId, userId, and username are required", http.StatusBadRequest)
		return
	}

	user := &models.User{ID: userID, Username: username}
	s.FM.RegisterUser(user)
	s.ensureFile(fileID, userID)

	if !s.FM.HasPermission(fileID, userID, func(p models.Permission) bool { return p.CanRead }) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}

	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("ws upgrade error: %v", err)
		return
	}

	client := &hub.Client{
		Hub:    s.Hub,
		Conn:   conn,
		Send:   make(chan []byte, 256),
		User:   user,
		FileID: fileID,
		// Virtual scroll: start at the top with an 18-line window.
		VisibleRange: filemanager.LineRange{Start: 0, End: 18},
		// Per-client cgo ring-buffer cache.
		Cache: linecache.New(),
	}

	s.Hub.Register <- client
	go client.WritePump()
	go client.ReadPump(s.handleEvent)
	go s.sendInit(client)

	go func() {
		time.Sleep(50 * time.Millisecond)
		s.Hub.BroadcastEvent(fileID, client, models.Event{
			Type:    models.EvtUserJoined,
			FileID:  fileID,
			Payload: models.PayloadUserJoined{User: user},
		})
	}()
}

func (s *Server) ensureFile(fileID, userID string) {
	// Check if file already exists (e.g., from upload)
	if _, _, err := s.FM.GetFile(fileID); err == nil {
		// File exists — don't overwrite it
		return
	}

	// File doesn't exist — create demo content as fallback
	demoLines := []string{
		"// Welcome to the collaborative editor!",
		"// Lock a line before editing it.",
		"// Multiple users can edit different lines simultaneously.",
		"",
		"func hello() {",
		`    fmt.Println("Hello, World!")`,
		"}",
		"",
		"// Each line has a version number.",
		"// Updates are rejected if your version is stale.",
	}
	s.FM.CreateFile(fileID, "demo.go", userID, demoLines)
}

func (s *Server) uploadUserFile(fileID, userInputFileName string, userID string, data []string) {
	s.FM.CreateFile(fileID, userInputFileName, userID, data)
}

// sendInit sends the INIT event (file metadata only, no Lines) followed by
// a RANGE_UPDATED event for the initial [0,18) window.
func (s *Server) sendInit(client *hub.Client) {
	file, mu, err := s.FM.GetFile(client.FileID)
	if err != nil {
		s.sendError(client, "INIT_ERROR", err.Error())
		return
	}

	// Build a file snapshot without Lines (they're json:"-" anyway).
	mu.RLock()
	initFile := &models.File{
		ID:          file.ID,
		Name:        file.Name,
		HeadUserID:  file.HeadUserID,
		TotalLines:  file.TotalLines,
		Tags:        file.Tags,
		Permissions: file.Permissions,
	}
	mu.RUnlock()

	s.Hub.DirectEvent(client, models.Event{
		Type:   models.EvtInit,
		FileID: client.FileID,
		Payload: models.PayloadInit{
			File:        initFile,
			ActiveUsers: []*models.User{client.User},
		},
	})

	// Immediately send the initial visible window.
	s.sendRangeForClient(client)
}

// sendRangeForClient sends a RANGE_UPDATED event for the client's current
// VisibleRange, populating missing cache slots from the file store.
func (s *Server) sendRangeForClient(client *hub.Client) {
	file, mu, err := s.FM.GetFile(client.FileID)
	if err != nil {
		return
	}

	mu.RLock()
	totalLines := len(file.Lines)
	mu.RUnlock()

	// Snapshot the cache pointer once — protects against a concurrent Close()
	// (disconnect) freeing the cgo cache while this goroutine is still using it.
	cache := client.CacheSnapshot()
	if cache == nil {
		// Client disconnected before we got here (e.g. React StrictMode
		// double-mount unmounted instantly) — nothing to send.
		return
	}

	r := client.VisibleRange

	// Clamp range to actual file size.
	if r.End > totalLines {
		r.End = totalLines
	}
	if r.Start >= r.End && totalLines > 0 {
		r.Start = 0
		if r.End == 0 {
			r.End = totalLines
			if r.End > 18 {
				r.End = 18
			}
		}
	}
	if totalLines == 0 {
		s.Hub.DirectEvent(client, models.Event{
			Type:   models.EvtRangeUpdated,
			FileID: client.FileID,
			Payload: models.PayloadRangeUpdate{
				Start: 0, End: 0, Lines: []*models.Line{},
			},
		})
		return
	}

	// Ask the cache which IDs are missing.
	missing := cache.QueryRange(r.Start, r.End)

	// Populate missing slots from the file store.
	mu.RLock()
	for _, id := range missing {
		if id >= 0 && id < len(file.Lines) {
			l := file.Lines[id]
			cache.Store(id, l.Version, l.Content)
		}
	}

	// Build response: merge cached Content/Version with live Lock/Queue.
	lines := make([]*models.Line, 0, r.End-r.Start)
	for id := r.Start; id < r.End; id++ {
		if id < 0 || id >= len(file.Lines) {
			continue
		}
		liveLine := file.Lines[id]
		cached, hit := cache.Get(id)
		content := liveLine.Content
		version := liveLine.Version
		if hit {
			content = cached.Content
			version = cached.Version
		}
		// Lock/Queue are NEVER cached — always read live.
		var lockCopy *models.LineLock
		if liveLine.Lock != nil {
			lk := *liveLine.Lock
			lockCopy = &lk
		}
		queueCopy := make([]models.QueueEntry, len(liveLine.Queue))
		copy(queueCopy, liveLine.Queue)

		lines = append(lines, &models.Line{
			ID:      id,
			Content: content,
			Version: version,
			Lock:    lockCopy,
			Queue:   queueCopy,
		})
	}
	mu.RUnlock()

	client.VisibleRange = r

	s.Hub.DirectEvent(client, models.Event{
		Type:   models.EvtRangeUpdated,
		FileID: client.FileID,
		Payload: models.PayloadRangeUpdate{
			Start: r.Start,
			End:   r.End,
			Lines: lines,
		},
	})
}

// refreshAllClientsOnFile re-sends the current window to every client on a file.
// Called after ADD_LINE / REMOVE_LINE since IDs shift.
func (s *Server) refreshAllClientsOnFile(fileID string) {
	clients := s.Hub.ClientsForFile(fileID)
	for _, c := range clients {
		s.sendRangeForClient(c)
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// EVENT DISPATCHER
// ─────────────────────────────────────────────────────────────────────────────

type rawEvent struct {
	Type    models.EventType `json:"type"`
	FileID  string           `json:"fileId"`
	UserID  string           `json:"userId"`
	Payload json.RawMessage  `json:"payload"`
}

func (s *Server) handleEvent(client *hub.Client, data []byte) {
	var raw rawEvent
	if err := json.Unmarshal(data, &raw); err != nil {
		s.sendError(client, "PARSE_ERROR", "invalid JSON")
		return
	}

	fileID := client.FileID
	userID := client.User.ID

	switch raw.Type {
	case models.EvtLockLine:
		var p models.PayloadLockLine
		if err := json.Unmarshal(raw.Payload, &p); err != nil {
			s.sendError(client, "PARSE_ERROR", err.Error())
			return
		}
		s.handleLockLine(client, fileID, userID, p.LineID)

	case models.EvtUnlockLine:
		var p models.PayloadLockLine
		if err := json.Unmarshal(raw.Payload, &p); err != nil {
			s.sendError(client, "PARSE_ERROR", err.Error())
			return
		}
		s.handleUnlockLine(client, fileID, userID, p.LineID, false)

	case models.EvtForceUnlock:
		var p models.PayloadLockLine
		if err := json.Unmarshal(raw.Payload, &p); err != nil {
			s.sendError(client, "PARSE_ERROR", err.Error())
			return
		}
		s.handleUnlockLine(client, fileID, userID, p.LineID, true)

	case models.EvtUpdateLine:
		var p models.PayloadUpdateLine
		if err := json.Unmarshal(raw.Payload, &p); err != nil {
			s.sendError(client, "PARSE_ERROR", err.Error())
			return
		}
		s.handleUpdateLine(client, fileID, userID, p)

	case models.EvtCreateTag:
		var p models.PayloadCreateTag
		if err := json.Unmarshal(raw.Payload, &p); err != nil {
			s.sendError(client, "PARSE_ERROR", err.Error())
			return
		}
		s.handleCreateTag(client, fileID, userID, p.TagName)

	case models.EvtWriteTagToFile:
		var p models.PayloadWriteTagToFile
		if err := json.Unmarshal(raw.Payload, &p); err != nil {
			s.sendError(client, "PARSE_ERROR", err.Error())
			return
		}
		s.handleWriteTagToFile(client, fileID, userID, p.TagName)

	case models.EvtInviteUser:
		var p models.PayloadInviteUser
		if err := json.Unmarshal(raw.Payload, &p); err != nil {
			s.sendError(client, "PARSE_ERROR", err.Error())
			return
		}
		s.handleInviteUser(client, fileID, userID, p)

	case models.EvtRemoveUser:
		var p models.PayloadRemoveUser
		if err := json.Unmarshal(raw.Payload, &p); err != nil {
			s.sendError(client, "PARSE_ERROR", err.Error())
			return
		}
		s.handleRemoveUser(client, fileID, userID, p.TargetUserID)

	case models.EvtRenewLock:
		var p models.PayloadLockLine
		if err := json.Unmarshal(raw.Payload, &p); err != nil {
			s.sendError(client, "PARSE_ERROR", err.Error())
			return
		}
		if err := s.FM.RenewLock(fileID, userID, p.LineID); err != nil {
			s.sendError(client, "RENEW_FAILED", err.Error())
		}

	case models.EvtAddLine:
		var p models.PayloadAddLine
		if err := json.Unmarshal(raw.Payload, &p); err != nil {
			s.sendError(client, "PARSE_ERROR", err.Error())
			return
		}
		s.handleAddLine(client, fileID, userID, p.AfterID)

	case models.EvtRemoveLine:
		var p models.PayloadLineRemoved
		if err := json.Unmarshal(raw.Payload, &p); err != nil {
			s.sendError(client, "PARSE_ERROR", err.Error())
			return
		}
		s.handleRemoveLine(client, fileID, userID, p.RemovedID)

	case models.EvtScrollDown:
		var p models.PayloadScroll
		if err := json.Unmarshal(raw.Payload, &p); err != nil {
			s.sendError(client, "PARSE_ERROR", err.Error())
			return
		}
		s.handleScroll(client, fileID, "SCROLL_DOWN", p.ScrollAmount)

	case models.EvtScrollUp:
		var p models.PayloadScroll
		if err := json.Unmarshal(raw.Payload, &p); err != nil {
			s.sendError(client, "PARSE_ERROR", err.Error())
			return
		}
		s.handleScroll(client, fileID, "SCROLL_UP", p.ScrollAmount)

	case models.EvtRefreshRange:
		s.sendRangeForClient(client)

	default:
		s.sendError(client, "UNKNOWN_EVENT", string(raw.Type))
	}

}

// ─────────────────────────────────────────────────────────────────────────────
// INDIVIDUAL EVENT HANDLERS
// ─────────────────────────────────────────────────────────────────────────────

// handleLockLine handles the full queue-aware lock protocol.
//
// BROADCAST LOGIC:
//
//	LockGranted → LINE_LOCKED (all) + LOCK_QUEUE_UPDATE (all, empty queue)
//	LockQueued  → QUEUED_FOR_LOCK (direct to requester only) + LOCK_QUEUE_UPDATE (all)
//
// We send LOCK_QUEUE_UPDATE to all clients on every lock request so every
// client always has an up-to-date view of who is waiting.
func (s *Server) handleLockLine(client *hub.Client, fileID, userID string, lineID int) {
	result, err := s.FM.LockLine(fileID, userID, lineID)
	if err != nil {
		s.sendError(client, "LOCK_FAILED", err.Error())
		return
	}

	switch result.Outcome {
	case filemanager.LockGranted:
		// Tell everyone the lock was acquired.
		s.Hub.BroadcastEvent(fileID, nil, models.Event{
			Type:   models.EvtLineLocked,
			FileID: fileID,
			Payload: models.PayloadLineLocked{
				LineID:   lineID,
				LockedBy: result.LockedBy,
				Username: result.LockedByName,
			},
		})

	case filemanager.LockQueued:
		// Tell the requester they're in the queue.
		s.Hub.DirectEvent(client, models.Event{
			Type:   models.EvtQueuedForLock,
			FileID: fileID,
			Payload: models.PayloadQueuedForLock{
				LineID:   lineID,
				Position: result.QueuePos,
				AheadOf:  result.HolderName,
			},
		})
	}

	// Always broadcast the updated queue to ALL clients.
	s.Hub.BroadcastEvent(fileID, nil, models.Event{
		Type:   models.EvtLockQueueUpdate,
		FileID: fileID,
		Payload: models.PayloadLockQueueUpdate{
			LineID: lineID,
			Queue:  result.UpdatedQueue,
		},
	})
}

// handleUnlockLine releases the lock and promotes the next waiter if any.
//
// BROADCAST LOGIC:
//
//	No next holder → LINE_UNLOCKED (all) + LOCK_QUEUE_UPDATE (all, empty)
//	Next holder    → LINE_LOCKED (all, new holder) + LOCK_QUEUE_UPDATE (all, remaining queue)
func (s *Server) handleUnlockLine(client *hub.Client, fileID, userID string, lineID int, force bool) {
	result, err := s.FM.UnlockLine(fileID, userID, lineID, force)
	if err != nil {
		s.sendError(client, "UNLOCK_FAILED", err.Error())
		return
	}

	if result.NextHolder != nil {
		// A queued user was promoted — broadcast LINE_LOCKED with new holder.
		s.Hub.BroadcastEvent(fileID, nil, models.Event{
			Type:   models.EvtLineLocked,
			FileID: fileID,
			Payload: models.PayloadLineLocked{
				LineID:   lineID,
				LockedBy: result.NextHolder.UserID,
				Username: result.NextHolder.Username,
			},
		})
	} else {
		// Line is now truly free.
		s.Hub.BroadcastEvent(fileID, nil, models.Event{
			Type:    models.EvtLineUnlocked,
			FileID:  fileID,
			Payload: models.PayloadLineUnlocked{LineID: lineID},
		})
	}

	// Always broadcast updated queue.
	s.Hub.BroadcastEvent(fileID, nil, models.Event{
		Type:   models.EvtLockQueueUpdate,
		FileID: fileID,
		Payload: models.PayloadLockQueueUpdate{
			LineID: lineID,
			Queue:  result.UpdatedQueue,
		},
	})
}

func (s *Server) handleUpdateLine(client *hub.Client, fileID, userID string, p models.PayloadUpdateLine) {
	line, err := s.FM.UpdateLine(fileID, userID, p.LineID, p.Version, p.Content)
	if err != nil {
		s.sendError(client, "UPDATE_FAILED", err.Error())
		return
	}
	// Update the cache with the new content (guard against a racing disconnect).
	if cache := client.CacheSnapshot(); cache != nil {
		cache.UpdateContent(line.ID, line.Version, line.Content)
	}

	s.Hub.BroadcastEvent(fileID, nil, models.Event{
		Type:   models.EvtLineUpdated,
		FileID: fileID,
		Payload: models.PayloadLineUpdated{
			LineID:  line.ID,
			Content: line.Content,
			Version: line.Version,
		},
	})
}

func (s *Server) handleCreateTag(client *hub.Client, fileID, userID, tagName string) {
	tag, err := s.FM.CreateTag(fileID, userID, tagName)
	if err != nil {
		s.sendError(client, "TAG_FAILED", err.Error())
		return
	}
	s.Hub.BroadcastEvent(fileID, nil, models.Event{
		Type:    models.EvtTagCreated,
		FileID:  fileID,
		Payload: models.PayloadTagCreated{Tag: tag},
	})
}

// handleWriteTagToFile writes the content of a named tag to disk and
// responds with TAG_WRITTEN on success (or an error event on failure).
func (s *Server) handleWriteTagToFile(client *hub.Client, fileID, userID, tagName string) {
	path, err := s.FM.WriteTagContentToFile(fileID, userID, tagName)
	if err != nil {
		s.sendError(client, "WRITE_TAG_FAILED", err.Error())
		return
	}

	s.Hub.BroadcastEvent(fileID, nil, models.Event{
		Type:   models.EvtTagWritten,
		FileID: fileID,
		Payload: models.PayloadTagWritten{
			TagName: tagName,
			Path:    path,
		},
	})
}

func (s *Server) handleInviteUser(client *hub.Client, fileID, userID string, p models.PayloadInviteUser) {
	target, err := s.FM.InviteUser(fileID, userID, p.Username, p.Role)
	if err != nil {
		s.sendError(client, "INVITE_FAILED", err.Error())
		return
	}
	s.Hub.BroadcastEvent(fileID, nil, models.Event{
		Type:    models.EvtUserJoined,
		FileID:  fileID,
		Payload: models.PayloadUserJoined{User: target},
	})
}

func (s *Server) handleRemoveUser(client *hub.Client, fileID, userID, targetUserID string) {
	if err := s.FM.RemoveUser(fileID, userID, targetUserID); err != nil {
		s.sendError(client, "REMOVE_FAILED", err.Error())
		return
	}
	s.Hub.BroadcastEvent(fileID, nil, models.Event{
		Type:    models.EvtUserRemoved,
		FileID:  fileID,
		Payload: map[string]string{"userId": targetUserID},
	})
}

// handleAddLine inserts a blank line and broadcasts LINE_ADDED, then
// refreshes every client's visible window (since IDs shift).
func (s *Server) handleAddLine(client *hub.Client, fileID, userID string, afterID int) {
	_, newLine, err := s.FM.AddLine(fileID, userID, afterID)
	if err != nil {
		s.sendError(client, "ADD_LINE_FAILED", err.Error())
		return
	}

	// Get updated total.
	file, mu, ferr := s.FM.GetFile(fileID)
	if ferr != nil {
		return
	}
	mu.RLock()
	total := file.TotalLines
	mu.RUnlock()

	s.Hub.BroadcastEvent(fileID, nil, models.Event{
		Type:   models.EvtLineAdded,
		FileID: fileID,
		Payload: models.PayloadLineAdded{
			InsertedAt: newLine.ID,
			Line:       newLine,
			TotalLines: total,
		},
	})

	// Refresh all clients so their windows reflect the new line ordering.
	go s.refreshAllClientsOnFile(fileID)
}

func (s *Server) handleRemoveLine(client *hub.Client, fileID, userID string, lineID int) {
	// Evict the removed line from the requesting client's cache
	// (guard against a racing disconnect).
	if cache := client.CacheSnapshot(); cache != nil {
		cache.Evict(lineID)
	}

	_, err := s.FM.RemoveLine(fileID, userID, lineID)
	if err != nil {
		s.sendError(client, "REMOVE_LINE_FAILED", err.Error())
		return
	}

	// Get updated total.
	file, mu, ferr := s.FM.GetFile(fileID)
	if ferr != nil {
		return
	}
	mu.RLock()
	total := file.TotalLines
	mu.RUnlock()

	s.Hub.BroadcastEvent(fileID, nil, models.Event{
		Type:   models.EvtLineRemoved,
		FileID: fileID,
		Payload: map[string]interface{}{
			"removedId":  lineID,
			"totalLines": total,
		},
	})

	// Refresh all clients so their windows reflect the removed line.
	go s.refreshAllClientsOnFile(fileID)
}

// handleScroll updates the client's visible window and sends RANGE_UPDATED.
func (s *Server) handleScroll(client *hub.Client, fileID, direction string, scrollAmount int) {
	file, mu, err := s.FM.GetFile(fileID)
	if err != nil {
		return
	}
	mu.RLock()
	totalLines := file.TotalLines
	mu.RUnlock()

	newRange := filemanager.LoadLines(direction, scrollAmount, client.VisibleRange, totalLines)

	// No change (sub-line scroll or boundary) — skip.
	if newRange.Start == client.VisibleRange.Start && newRange.End == client.VisibleRange.End {
		return
	}

	client.VisibleRange = newRange
	s.sendRangeForClient(client)
}

func (s *Server) sendError(client *hub.Client, code, message string) {
	s.Hub.DirectEvent(client, models.Event{
		Type:    models.EvtError,
		Payload: models.PayloadError{Code: code, Message: message},
	})
}
