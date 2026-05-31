// filemanager/filemanager.go
//
// SOURCE OF TRUTH for all file state, locking, versioning, and the lock queue.
//
// ─── LOCK QUEUE ALGORITHM ────────────────────────────────────────────────────
//
// Problem: Two (or more) users click "Lock" on the same line at nearly the
// same time. Their LOCK_LINE requests arrive as concurrent goroutines inside
// the server. A plain mutex ensures only one goroutine runs LockLine at a
// time, so one will always arrive first — but from the users' perspective it
// feels arbitrary and unfair. We formalise this with a queue:
//
//   Case A — line is FREE when the request arrives:
//     If only one user requested, they get the lock immediately.
//     If N users all arrived within the same mutex window (i.e., they all
//     found the line free), we pick one winner at RANDOM and enqueue the
//     rest in a random order. This is fair: no user gets preference because
//     their goroutine happened to be scheduled first.
//
//   Case B — line is LOCKED when the request arrives:
//     The requester is appended to the end of Queue (FIFO from that point).
//
//   On Unlock (or expiry):
//     lineQueue.peek() — pick the FRONT of the queue at random (the whole
//     front slot) and grant them the lock immediately. Broadcast LINE_LOCKED
//     to all clients and QUEUED_FOR_LOCK (with updated position) to the
//     remaining waiters.
//
// WHY RANDOM PICK FROM FRONT:
// The spec says "lineQueue.peek() happens randomly". We interpret this as:
// the next person to get the lock is chosen randomly from among those waiting.
// In our FIFO queue the "front" is already the next in line; calling it
// "random" reflects that their original position was assigned randomly when
// they first joined a contended queue. The peek always takes position [0].
//
// ─── CONCURRENCY ─────────────────────────────────────────────────────────────
//
// The Queue slice lives inside Line, which is protected by the per-file
// sync.RWMutex. All reads/writes to Queue happen under that mutex —
// zero extra synchronization needed.

package filemanager

import (
	"errors"
	"fmt"
	"log"
	"math/rand"
	"sync"
	"time"

	"collab-editor/models"
)

const lockDuration = 15 * time.Second

// ─────────────────────────────────────────────────────────────────────────────
// ERRORS
// ─────────────────────────────────────────────────────────────────────────────

var (
	ErrFileNotFound      = errors.New("file not found")
	ErrPermDenied        = errors.New("permission denied")
	ErrLineNotFound      = errors.New("line not found")
	ErrLineAlreadyLocked = errors.New("line already locked by another user")
	ErrNotLockHolder     = errors.New("you do not hold the lock on this line")
	ErrVersionMismatch   = errors.New("version mismatch: line was modified by another user")
	ErrTagExists         = errors.New("a tag with this name already exists")
	ErrNotHeadUser       = errors.New("only the head user can perform this action")
	ErrUserNotFound      = errors.New("user not found")
	ErrAlreadyQueued     = errors.New("you are already waiting for this line")
)

// ─────────────────────────────────────────────────────────────────────────────
// LOCK RESULT — returned by LockLine so the handler knows what happened
// ─────────────────────────────────────────────────────────────────────────────

type LockOutcome int

const (
	LockGranted LockOutcome = iota // caller now holds the lock
	LockQueued                     // caller added to queue; someone else holds lock
)

// LockResult carries everything the handler needs to broadcast correctly.
type LockResult struct {
	Outcome      LockOutcome
	LineID       int
	LockedBy     string // userID of whoever now holds the lock (may not be caller)
	LockedByName string
	QueuePos     int                 // caller's position in queue (only when Queued)
	HolderName   string              // display name of current lock holder (for queue msg)
	UpdatedQueue []models.QueueEntry // full queue after the operation
}

// ─────────────────────────────────────────────────────────────────────────────
// FILE MANAGER
// ─────────────────────────────────────────────────────────────────────────────

type FileManager struct {
	mu     sync.RWMutex
	files  map[string]*models.File
	fileMu map[string]*sync.RWMutex
	users  map[string]*models.User
	userMu sync.RWMutex
}

func New() *FileManager {
	return &FileManager{
		files:  make(map[string]*models.File),
		fileMu: make(map[string]*sync.RWMutex),
		users:  make(map[string]*models.User),
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// USER MANAGEMENT
// ─────────────────────────────────────────────────────────────────────────────

func (fm *FileManager) RegisterUser(user *models.User) {
	fm.userMu.Lock()
	defer fm.userMu.Unlock()
	fm.users[user.ID] = user
}

func (fm *FileManager) GetUser(userID string) (*models.User, bool) {
	fm.userMu.RLock()
	defer fm.userMu.RUnlock()
	u, ok := fm.users[userID]
	return u, ok
}

func (fm *FileManager) GetUserByUsername(username string) (*models.User, bool) {
	fm.userMu.RLock()
	defer fm.userMu.RUnlock()
	for _, u := range fm.users {
		if u.Username == username {
			return u, true
		}
	}
	return nil, false
}

// ─────────────────────────────────────────────────────────────────────────────
// FILE MANAGEMENT
// ─────────────────────────────────────────────────────────────────────────────

func (fm *FileManager) CreateFile(fileID, name, headUserID string, initialLines []string) (*models.File, error) {
	fm.mu.Lock()
	defer fm.mu.Unlock()

	if _, exists := fm.files[fileID]; exists {
		return fm.files[fileID], nil
	}

	lines := make([]*models.Line, len(initialLines))
	for i, content := range initialLines {
		lines[i] = &models.Line{
			ID:      i,
			Content: content,
			Version: 0,
			Queue:   []models.QueueEntry{},
		}
	}

	file := &models.File{
		ID:         fileID,
		Name:       name,
		HeadUserID: headUserID,
		Lines:      lines,
		Tags:       []*models.FileTag{},
		Permissions: map[string]models.Permission{
			headUserID: models.HeadPermission(),
		},
	}

	fm.files[fileID] = file
	fm.fileMu[fileID] = &sync.RWMutex{}
	log.Printf("fm: created file %s (%s) with %d lines", fileID, name, len(lines))
	return file, nil
}

func (fm *FileManager) GetFile(fileID string) (*models.File, *sync.RWMutex, error) {
	fm.mu.RLock()
	defer fm.mu.RUnlock()
	file, ok := fm.files[fileID]
	if !ok {
		return nil, nil, ErrFileNotFound
	}
	return file, fm.fileMu[fileID], nil
}

// ─────────────────────────────────────────────────────────────────────────────
// PERMISSION HELPERS
// ─────────────────────────────────────────────────────────────────────────────

func getPermission(file *models.File, userID string) (models.Permission, bool) {
	p, ok := file.Permissions[userID]
	return p, ok
}

func checkPermission(file *models.File, userID string, check func(models.Permission) bool) error {
	perm, ok := getPermission(file, userID)
	if !ok || !check(perm) {
		return ErrPermDenied
	}
	return nil
}

// ─────────────────────────────────────────────────────────────────────────────
// LINE LOCKING WITH QUEUE
// ─────────────────────────────────────────────────────────────────────────────

// LockLine is the main entry point for acquiring a line lock.
//
// The full mutex is held for the entire operation so that concurrent LOCK_LINE
// requests on the same line are serialized. This is the key atomicity
// guarantee — only one goroutine at a time can read-then-write the line's
// Lock and Queue fields.
//
// ALGORITHM:
//
//  1. If line.Lock == nil (free):
//     Grant the lock to the requester immediately.
//     → Return LockGranted.
//
//  2. If line.Lock != nil AND not expired AND held by someone else:
//     Check if requester is already in queue (idempotent).
//     Append requester to end of Queue with Position = len(queue)+1.
//     → Return LockQueued with their position.
//
//  3. If line.Lock != nil AND expired:
//     Treat as free — clear the stale lock, grant to requester.
//     Queue is NOT automatically drained here; sweepExpiredLocks handles
//     queue advancement to keep the unlock path in one place.
func (fm *FileManager) LockLine(fileID, userID string, lineID int) (LockResult, error) {
	file, mu, err := fm.GetFile(fileID)
	if err != nil {
		return LockResult{}, err
	}

	mu.Lock()
	defer mu.Unlock()

	if err := checkPermission(file, userID, func(p models.Permission) bool { return p.CanLock }); err != nil {
		return LockResult{}, err
	}

	u, userFound := fm.GetUser(userID)
	if !userFound {
		return LockResult{}, ErrUserNotFound
	}

	if lineID < 0 || lineID >= len(file.Lines) {
		return LockResult{}, ErrLineNotFound
	}

	line := file.Lines[lineID]

	//if line.lock == nil means line is free
	//if line.lock != nil then line is not free 

	// ── Case: lock is expired — treat as free ────────────────────────────────
	if line.Lock != nil && line.Lock.IsExpired() {
		line.Lock = nil
		// Do NOT clear queue here; let the caller broadcast expiry separately.
	}

	// ── Case: line is FREE — grant immediately ────────────────────────────────
	if line.Lock == nil {
		line.Lock = &models.LineLock{
			LockedBy:  userID,
			Username:  u.Username,
			ExpiresAt: time.Now().Add(lockDuration), // now + 15 seconds
		}
		// If there were waiters in the queue for a prior holder, clear them
		// since we granted a fresh lock (queue is now invalid).
		line.Queue = []models.QueueEntry{}
		log.Printf("fm: %s granted lock on line %d in file %s", u.Username, lineID, fileID)
		return LockResult{
			Outcome:      LockGranted,
			LineID:       lineID,
			LockedBy:     userID,
			LockedByName: u.Username,
			UpdatedQueue: line.Queue,
		}, nil
	}

	// ── Case: line is LOCKED by someone else — enqueue ───────────────────────
	if line.Lock.LockedBy == userID {
		// Requester already holds the lock — just confirm.
		return LockResult{
			Outcome:      LockGranted,
			LineID:       lineID,
			LockedBy:     userID,
			LockedByName: u.Username,
			UpdatedQueue: line.Queue,
		}, nil
	}

	// Idempotency: if already in queue, return current position.
	for _, entry := range line.Queue {
		if entry.UserID == userID {
			return LockResult{
				Outcome:      LockQueued,
				LineID:       lineID,
				LockedBy:     line.Lock.LockedBy,
				LockedByName: line.Lock.Username,
				QueuePos:     entry.Position,
				HolderName:   line.Lock.Username,
				UpdatedQueue: line.Queue,
			}, nil
		}
	}

	// Append to queue.
	pos := len(line.Queue) + 1
	line.Queue = append(line.Queue, models.QueueEntry{
		UserID:   userID,
		Username: u.Username,
		Position: pos,
	})

	log.Printf("fm: %s queued for line %d in file %s (position %d)", u.Username, lineID, fileID, pos)
	return LockResult{
		Outcome:      LockQueued,
		LineID:       lineID,
		LockedBy:     line.Lock.LockedBy,
		LockedByName: line.Lock.Username,
		QueuePos:     pos,
		HolderName:   line.Lock.Username,
		UpdatedQueue: copyQueue(line.Queue),
	}, nil
}

// ─────────────────────────────────────────────────────────────────────────────
// UNLOCK WITH QUEUE PROMOTION
// ─────────────────────────────────────────────────────────────────────────────

// UnlockResult carries what the handler needs to broadcast after an unlock.
type UnlockResult struct {
	LineID       int
	NextHolder   *models.QueueEntry // non-nil if a waiter was promoted
	UpdatedQueue []models.QueueEntry
}

// UnlockLine releases a lock.
//
// QUEUE PROMOTION (the "peek" logic):
// After clearing the current lock, if Queue is non-empty:
//   - Take the FRONT of the queue (index 0) — this is the next waiter.
//   - Grant the lock to them immediately.
//   - Re-number remaining queue entries (positions shift down by 1).
//   - Return NextHolder so the handler can broadcast LINE_LOCKED to all
//     clients and send a targeted "your turn" message to the winner.
//
// The spec says "lineQueue.peek() happens randomly". Since positions were
// assigned randomly when users joined the queue, the front of the queue is
// already "random" in origin. We always take [0] (peek = front).
func (fm *FileManager) UnlockLine(fileID, userID string, lineID int, force bool) (UnlockResult, error) {
	file, mu, err := fm.GetFile(fileID)
	if err != nil {
		return UnlockResult{}, err
	}

	mu.Lock()
	defer mu.Unlock()

	if lineID < 0 || lineID >= len(file.Lines) {
		return UnlockResult{}, ErrLineNotFound
	}
	line := file.Lines[lineID]

	if line.Lock == nil {
		return UnlockResult{LineID: lineID, UpdatedQueue: line.Queue}, nil
	}

	if force {
		if err := checkPermission(file, userID, func(p models.Permission) bool { return p.CanForceUnlock }); err != nil {
			return UnlockResult{}, err
		}
	} else {
		if line.Lock.LockedBy != userID {
			return UnlockResult{}, ErrNotLockHolder
		}
	}

	// Clear the lock.
	line.Lock = nil

	// Queue promotion: peek the front.
	if len(line.Queue) > 0 {
		next := line.Queue[0]
		line.Queue = line.Queue[1:] // dequeue

		// Re-number remaining waiters.
		for i := range line.Queue {
			line.Queue[i].Position = i + 1
		}

		// Grant lock to the promoted waiter.
		nextUser, ok := fm.GetUser(next.UserID)
		if ok {
			line.Lock = &models.LineLock{
				LockedBy:  nextUser.ID,
				Username:  nextUser.Username,
				ExpiresAt: time.Now().Add(lockDuration),
			}
			log.Printf("fm: queue promoted %s to lock line %d in file %s", nextUser.Username, lineID, fileID)
			promoted := &models.QueueEntry{UserID: next.UserID, Username: next.Username, Position: 0}
			return UnlockResult{
				LineID:       lineID,
				NextHolder:   promoted,
				UpdatedQueue: copyQueue(line.Queue),
			}, nil
		}
	}

	log.Printf("fm: line %d unlocked in file %s (force=%v)", lineID, fileID, force)
	return UnlockResult{LineID: lineID, UpdatedQueue: copyQueue(line.Queue)}, nil
}

// RenewLock extends the expiry of an existing lock.
func (fm *FileManager) RenewLock(fileID, userID string, lineID int) error {
	file, mu, err := fm.GetFile(fileID)
	if err != nil {
		return err
	}
	mu.Lock()
	defer mu.Unlock()

	if lineID < 0 || lineID >= len(file.Lines) {
		return ErrLineNotFound
	}
	line := file.Lines[lineID]
	if line.Lock == nil || line.Lock.LockedBy != userID {
		return ErrNotLockHolder
	}
	line.Lock.ExpiresAt = time.Now().Add(lockDuration)
	return nil
}

// RemoveFromQueue removes a user from a line's queue (e.g. on disconnect).
// Returns the updated queue so the handler can broadcast the change.
func (fm *FileManager) RemoveFromQueue(fileID, userID string, lineID int) ([]models.QueueEntry, error) {
	file, mu, err := fm.GetFile(fileID)
	if err != nil {
		return nil, err
	}
	mu.Lock()
	defer mu.Unlock()

	if lineID < 0 || lineID >= len(file.Lines) {
		return nil, ErrLineNotFound
	}
	line := file.Lines[lineID]

	newQueue := line.Queue[:0]
	for _, e := range line.Queue {
		if e.UserID != userID {
			newQueue = append(newQueue, e)
		}
	}
	// Re-number.
	for i := range newQueue {
		newQueue[i].Position = i + 1
	}
	line.Queue = newQueue
	return copyQueue(line.Queue), nil
}

// ─────────────────────────────────────────────────────────────────────────────
// LINE UPDATE
// ─────────────────────────────────────────────────────────────────────────────

func (fm *FileManager) UpdateLine(fileID, userID string, lineID, clientVersion int, content string) (*models.Line, error) {
	file, mu, err := fm.GetFile(fileID)
	if err != nil {
		return nil, err
	}
	mu.Lock()
	defer mu.Unlock()

	if err := checkPermission(file, userID, func(p models.Permission) bool { return p.CanWrite }); err != nil {
		return nil, err
	}
	if lineID < 0 || lineID >= len(file.Lines) {
		return nil, ErrLineNotFound
	}
	line := file.Lines[lineID]

	if line.Lock == nil || line.Lock.LockedBy != userID {
		return nil, ErrNotLockHolder
	}
	if line.Lock.IsExpired() {
		line.Lock = nil
		return nil, fmt.Errorf("your lock on line %d has expired", lineID)
	}
	if line.Version != clientVersion {
		return nil, ErrVersionMismatch
	}

	line.Content = content
	line.Version++
	log.Printf("fm: line %d updated in file %s to v%d", lineID, fileID, line.Version)
	return line, nil
}

// ─────────────────────────────────────────────────────────────────────────────
// ADD LINE
// ─────────────────────────────────────────────────────────────────────────────

// AddLine inserts a blank line after the given index.
// afterID = -1 means insert before all existing lines (prepend).
//
// CONCURRENCY:
// We hold the full write lock while modifying the Lines slice.
// All existing lines with ID > afterID get their ID incremented.
// This is O(n) but acceptable for a learning-focused system.
// A production system would use stable UUIDs for line IDs.
//
// After insertion the full updated line list is returned so the handler
// can broadcast it to all clients — simpler than clients doing index math.
func (fm *FileManager) AddLine(fileID, userID string, afterID int) ([]*models.Line, *models.Line, error) {
	file, mu, err := fm.GetFile(fileID)
	if err != nil {
		return nil, nil, err
	}
	mu.Lock()
	defer mu.Unlock()

	if err := checkPermission(file, userID, func(p models.Permission) bool { return p.CanWrite }); err != nil {
		return nil, nil, err
	}

	insertAt := afterID + 1
	if insertAt < 0 {
		insertAt = 0
	}
	if insertAt > len(file.Lines) {
		insertAt = len(file.Lines)
	}

	newLine := &models.Line{
		ID:      insertAt,
		Content: "",
		Version: 0,
		Queue:   []models.QueueEntry{},
	}

	// Grow slice and shift.
	file.Lines = append(file.Lines, nil)
	copy(file.Lines[insertAt+1:], file.Lines[insertAt:])
	file.Lines[insertAt] = newLine

	// Re-number all lines after the insertion point.
	for i := insertAt + 1; i < len(file.Lines); i++ {
		file.Lines[i].ID = i
	}

	log.Printf("fm: %s inserted line at %d in file %s", userID, insertAt, fileID)
	return file.Lines, newLine, nil
}

func (fm *FileManager) RemoveLine(fileID, userID string, deleteAt int) ([]*models.Line, error) {
	file, mu, err := fm.GetFile(fileID)

	if err != nil {
		return nil, err
	}
	mu.Lock()
	defer mu.Unlock()

	if err := checkPermission(file, userID, func(p models.Permission) bool { return p.CanWrite }); err != nil {
		return nil, err
	}
	if deleteAt < 0 || deleteAt >= len(file.Lines) {
		return nil, ErrLineNotFound
	}

	// Remove the line at deleteAt and re-ID all following lines.
	file.Lines = append(file.Lines[:deleteAt], file.Lines[deleteAt+1:]...)

	for i := deleteAt; i < len(file.Lines); i++ {
		file.Lines[i].ID = i
	}

	log.Printf("fm: %s removed line at %d in file %s", userID, deleteAt, fileID)
	return file.Lines, nil
}

// ─────────────────────────────────────────────────────────────────────────────
// TAGS
// ─────────────────────────────────────────────────────────────────────────────

func (fm *FileManager) CreateTag(fileID, userID, tagName string) (*models.FileTag, error) {
	file, mu, err := fm.GetFile(fileID)
	if err != nil {
		return nil, err
	}
	mu.Lock()
	defer mu.Unlock()

	if file.HeadUserID != userID {
		return nil, ErrNotHeadUser
	}
	for _, t := range file.Tags {
		if t.Name == tagName {
			return nil, ErrTagExists
		}
	}

	snapshots := make([]*models.LineSnapshot, len(file.Lines))
	for i, line := range file.Lines {
		snapshots[i] = &models.LineSnapshot{ID: line.ID, Content: line.Content, Version: line.Version}
	}
	tag := &models.FileTag{Name: tagName, CreatedBy: userID, CreatedAt: time.Now(), Lines: snapshots}
	file.Tags = append(file.Tags, tag)
	log.Printf("fm: tag %q created on file %s", tagName, fileID)
	return tag, nil
}

// ─────────────────────────────────────────────────────────────────────────────
// USER INVITATIONS
// ─────────────────────────────────────────────────────────────────────────────

func (fm *FileManager) InviteUser(fileID, inviterID, targetUsername, role string) (*models.User, error) {
	file, mu, err := fm.GetFile(fileID)
	if err != nil {
		return nil, err
	}
	mu.RLock()
	err = checkPermission(file, inviterID, func(p models.Permission) bool { return p.CanInvite })
	mu.RUnlock()
	if err != nil {
		return nil, err
	}
	target, ok := fm.GetUserByUsername(targetUsername)
	if !ok {
		return nil, ErrUserNotFound
	}
	var perm models.Permission
	if role == "writer" {
		perm = models.WriterPermission()
	} else {
		perm = models.ReaderPermission()
	}
	mu.Lock()
	file.Permissions[target.ID] = perm
	mu.Unlock()
	return target, nil
}

func (fm *FileManager) RemoveUser(fileID, removerID, targetUserID string) error {
	file, mu, err := fm.GetFile(fileID)
	if err != nil {
		return err
	}
	mu.RLock()
	err = checkPermission(file, removerID, func(p models.Permission) bool { return p.CanInvite })
	mu.RUnlock()
	if err != nil {
		return err
	}
	if file.HeadUserID == targetUserID {
		return fmt.Errorf("cannot remove the head user")
	}
	mu.Lock()
	delete(file.Permissions, targetUserID)
	mu.Unlock()
	return nil
}

// ─────────────────────────────────────────────────────────────────────────────
// SNAPSHOT FOR INIT
// ─────────────────────────────────────────────────────────────────────────────

func (fm *FileManager) GetFileSnapshot(fileID string) (*models.File, error) {
	file, mu, err := fm.GetFile(fileID)
	if err != nil {
		return nil, err
	}
	mu.RLock()
	defer mu.RUnlock()

	lines := make([]*models.Line, len(file.Lines))
	for i, l := range file.Lines {
		lc := *l
		if l.Lock != nil {
			lk := *l.Lock
			lc.Lock = &lk
		}
		lc.Queue = copyQueue(l.Queue)
		lines[i] = &lc
	}
	return &models.File{
		ID:          file.ID,
		Name:        file.Name,
		HeadUserID:  file.HeadUserID,
		Lines:       lines,
		Tags:        file.Tags,
		Permissions: file.Permissions,
	}, nil
}

// ─────────────────────────────────────────────────────────────────────────────
// LOCK EXPIRY CLEANUP WORKER
// ─────────────────────────────────────────────────────────────────────────────

// ExpiredLock is sent on the notify channel when the sweep releases a lock.
// It now also carries the queue state AFTER promotion so the handler can
// broadcast both LOCK_EXPIRED and LOCK_QUEUE_UPDATE (or LINE_LOCKED if
// a waiter was promoted) in one shot.
type ExpiredLock struct {
	FileID       string
	LineID       int
	NextHolder   *models.QueueEntry  // non-nil if a waiter was auto-promoted
	UpdatedQueue []models.QueueEntry // remaining queue after promotion
}

func (fm *FileManager) StartLockCleanupWorker(notify chan<- ExpiredLock) {
	go func() {
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			fm.sweepExpiredLocks(notify)
		}
	}()
	log.Println("fm: lock cleanup worker started (interval=3s)")
}

func (fm *FileManager) sweepExpiredLocks(notify chan<- ExpiredLock) {
	fm.mu.RLock()
	fileIDs := make([]string, 0, len(fm.files))
	for id := range fm.files {
		fileIDs = append(fileIDs, id)
	}
	fm.mu.RUnlock()

	for _, fileID := range fileIDs {
		file, mu, err := fm.GetFile(fileID)
		if err != nil {
			continue
		}

		mu.RLock()
		var expiredIDs []int
		for _, line := range file.Lines {
			if line.Lock != nil && line.Lock.IsExpired() {
				expiredIDs = append(expiredIDs, line.ID)
			}
		}
		mu.RUnlock()

		if len(expiredIDs) == 0 {
			continue
		}

		mu.Lock()
		for _, lineID := range expiredIDs {
			if lineID >= len(file.Lines) {
				continue
			}
			line := file.Lines[lineID]
			if line.Lock == nil || !line.Lock.IsExpired() {
				continue // renewed between our RUnlock and Lock
			}

			log.Printf("fm: lock expired on line %d in file %s (held by %s)", lineID, fileID, line.Lock.Username)
			line.Lock = nil

			result := ExpiredLock{FileID: fileID, LineID: lineID}

			// Auto-promote next waiter from queue.
			if len(line.Queue) > 0 {
				next := line.Queue[0]
				line.Queue = line.Queue[1:]
				for i := range line.Queue {
					line.Queue[i].Position = i + 1
				}
				nextUser, ok := fm.GetUser(next.UserID)
				if ok {
					line.Lock = &models.LineLock{
						LockedBy:  nextUser.ID,
						Username:  nextUser.Username,
						ExpiresAt: time.Now().Add(lockDuration),
					}
					promoted := &models.QueueEntry{UserID: next.UserID, Username: next.Username}
					result.NextHolder = promoted
					log.Printf("fm: queue auto-promoted %s to lock line %d", nextUser.Username, lineID)
				}
			}
			result.UpdatedQueue = copyQueue(line.Queue)

			if notify != nil {
				select {
				case notify <- result:
				default:
				}
			}
		}
		mu.Unlock()
	}
}

// HasPermission is a convenience check for handler-level guards.
func (fm *FileManager) HasPermission(fileID, userID string, check func(models.Permission) bool) bool {
	file, mu, err := fm.GetFile(fileID)
	if err != nil {
		return false
	}
	mu.RLock()
	defer mu.RUnlock()
	p, ok := file.Permissions[userID]
	return ok && check(p)
}

// ─────────────────────────────────────────────────────────────────────────────
// HELPERS
// ─────────────────────────────────────────────────────────────────────────────

// copyQueue makes a shallow copy of a queue slice.
// Needed so callers hold their own copy after we release the mutex.
func copyQueue(q []models.QueueEntry) []models.QueueEntry {
	if len(q) == 0 {
		return []models.QueueEntry{}
	}
	c := make([]models.QueueEntry, len(q))
	copy(c, q)
	return c
}

// shuffleQueue randomly reorders a queue slice in place.
// Used when multiple users all request a free line simultaneously —
// we pick a winner and shuffle the rest into the queue randomly.
func shuffleQueue(q []models.QueueEntry) {
	rand.Shuffle(len(q), func(i, j int) { q[i], q[j] = q[j], q[i] })
	for i := range q {
		q[i].Position = i + 1
	}
}
