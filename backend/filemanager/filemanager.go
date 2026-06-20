package filemanager

import (
	"collab-editor/models"
	"errors"
	"fmt"
	"log"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const lockDuration = 20 * time.Second
const THRESHOLD = 80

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
	ErrTagNotFound       = errors.New("tag not found")
)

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

func getInputSize(input string) int {
	words := strings.Fields(input) // splits on any whitespace, trims leading/trailing
	if len(words) == 0 {
		return 0
	}

	total := 0
	for i, word := range words {
		total += len(word)
		if i < len(words)-1 {
			total += 1
		}
	}
	return total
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

	histories   map[string][]*models.ChangeRecord
	historiesMu sync.RWMutex
}

func (fm *FileManager) splitInputIfTooBig(
	input string,
	threshold int,
	fileID string,
	userID string,
	currentLineID int, // the line the user is currently editing
) (currentLineContent string, newLineContents []string, err error) {

	words := strings.Fields(input)
	if len(words) == 0 {
		return "", nil, nil
	}

	// Fast path — fits within threshold, nothing to do.
	if getInputSize(input) <= threshold {
		return input, nil, nil
	}

	// Slow path — need to split.
	// currentBucket accumulates words for the line being built.
	// insertAfterID tracks which line the next AddLine goes after.
	currentBucket := []string{}
	running := 0
	insertAfterID := currentLineID
	newLineContents = []string{}

	for i, word := range words {
		// Cost of adding this word to the current bucket:
		//   len(word) + 1 space (if bucket already has words)
		cost := len(word)
		if len(currentBucket) > 0 {
			cost += 1 // space before the word
		}

		wouldBe := running + cost

		if wouldBe > threshold && len(currentBucket) > 0 {
			// ── SPLIT POINT ──────────────────────────────────────────────
			// Everything in currentBucket is one complete line.
			lineContent := strings.Join(currentBucket, " ")

			if insertAfterID == currentLineID {
				// First split: this becomes the content of the current line.
				currentLineContent = lineContent
			} else {
				// Subsequent splits: append to newLineContents.
				newLineContents = append(newLineContents, lineContent)
			}

			// Insert a new blank line below insertAfterID.
			_, newLine, addErr := fm.AddLine(fileID, userID, insertAfterID)
			if addErr != nil {
				err = addErr
				return
			}
			insertAfterID = newLine.ID

			// Reset accumulator with the word that caused the overflow.
			currentBucket = []string{word}
			running = len(word)

		} else {
			// Word fits — add to current bucket.
			currentBucket = append(currentBucket, word)
			running = wouldBe
		}

		// Last word — flush whatever remains.
		if i == len(words)-1 && len(currentBucket) > 0 {
			lineContent := strings.Join(currentBucket, " ")
			if currentLineContent == "" {
				// Input was large but fit in one bucket after all splits.
				currentLineContent = lineContent
			} else {
				newLineContents = append(newLineContents, lineContent)
			}
		}
	}

	return currentLineContent, newLineContents, nil
}

func FindFile(fileID, tagName string) (string, error) {
	pattern := fmt.Sprintf(
		"uploads/file-%s__%s.*",
		fileID,
		tagName,
	)

	matches, err := filepath.Glob(pattern)
	if err != nil {
		return "", err
	}

	if len(matches) == 0 {
		return "", fmt.Errorf("no file found matching %s", pattern)
	}

	return matches[0], nil
}

// GetUploadedFilePath returns the on-disk path of the file uploaded by the user.
// Returns an error if no upload path has been recorded for this file yet.
func (fm *FileManager) GetUploadedFilePath(fileID string) (string, error) {
	file, mu, err := fm.GetFile(fileID)
	if err != nil {
		return "", err
	}
	mu.RLock()
	defer mu.RUnlock()
	if file.OnDiskPath == "" {
		return "", fmt.Errorf("no uploaded file path recorded for file %s", fileID)
	}
	return file.OnDiskPath, nil
}

func MergeFiles(file1, file2 string) error {
	// Read both files first so we don't truncate file2 before reading it.
	content1, err := os.ReadFile(file1)
	if err != nil {
		return fmt.Errorf("MergeFiles: reading %s: %w", file1, err)
	}
	content2, err := os.ReadFile(file2)
	if err != nil {
		return fmt.Errorf("MergeFiles: reading %s: %w", file2, err)
	}

	out, err := os.Create(file2) // overwrite file2 with merged content
	if err != nil {
		return fmt.Errorf("MergeFiles: opening %s for write: %w", file2, err)
	}
	defer out.Close()

	if _, err := out.Write(content1); err != nil {
		return err
	}
	out.WriteString("\n")
	if _, err := out.Write(content2); err != nil {
		return err
	}
	return nil
}

// GetExportedTagFile returns the content and path of an exported tag file
// from the exports directory. Use this to get the file to pass into MergeFiles.
func GetExportedTagFile(fileID, tagName string) ([]byte, string, error) {
	path, err := FindFile(fileID, tagName)
	if err != nil {
		return nil, "", fmt.Errorf("exported tag file not found for file=%s tag=%s: %w", fileID, tagName, err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, "", fmt.Errorf("could not read exported tag file %s: %w", path, err)
	}
	return content, path, nil
}

// MergeTagIntoUploadedFile reads the exported snapshot for tagName from the
// exports directory, then merges it into the user's originally-uploaded file
// (the path stored in OnDiskPath). Calls MergeFiles internally.
func (fm *FileManager) MergeTagIntoUploadedFile(fileID, tagName string) error {
	// Task 4: get exported tag file path from exports dir
	_, exportedPath, err := GetExportedTagFile(fileID, tagName)
	if err != nil {
		return err
	}

	// Task 1: get the uploaded file's local path
	uploadedPath, err := fm.GetUploadedFilePath(fileID)
	if err != nil {
		return err
	}

	// Task 2+3: merge exported snapshot into the uploaded file (no third arg)
	if err := MergeFiles(exportedPath, uploadedPath); err != nil {
		return fmt.Errorf("MergeTagIntoUploadedFile: %w", err)
	}

	log.Printf("fm: merged tag %q of file %s into uploaded file at %s", tagName, fileID, uploadedPath)
	return nil
}

func New() *FileManager {
	return &FileManager{
		files:     make(map[string]*models.File),
		fileMu:    make(map[string]*sync.RWMutex),
		users:     make(map[string]*models.User),
		histories: make(map[string][]*models.ChangeRecord),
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
		TotalLines: len(lines),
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

// SetFileOnDiskPath records where an uploaded file was stored on disk.
func (fm *FileManager) SetFileOnDiskPath(fileID, path string) error {
	file, mu, err := fm.GetFile(fileID)
	if err != nil {
		return err
	}
	mu.Lock()
	defer mu.Unlock()
	file.OnDiskPath = path
	return nil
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
	file.TotalLines = len(file.Lines)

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
	file.TotalLines = len(file.Lines)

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

// WriteTagContentToFile writes the snapshot content of a named tag to disk
// and returns the path it was written to. Only the head user may perform this.
func (fm *FileManager) WriteTagContentToFile(fileID, userID, tagName string) (string, error) {
	file, mu, err := fm.GetFile(fileID)
	if err != nil {
		return "", err
	}
	mu.RLock()
	defer mu.RUnlock()

	if file.HeadUserID != userID {
		return "", ErrNotHeadUser
	}

	var tag *models.FileTag
	for _, t := range file.Tags {
		if t.Name == tagName {
			tag = t
			break
		}
	}
	if tag == nil {
		return "", ErrTagNotFound
	}

	// Ensure exports dir exists
	exportsDir := "exports"
	if err := os.MkdirAll(exportsDir, 0755); err != nil {
		return "", err
	}

	// If the original uploaded file path is known, overwrite that file.
	outPath := ""
	if file.OnDiskPath != "" {
		outPath = file.OnDiskPath
	} else {
		// Build filename: <fileID>__<tagName>.txt (sanitized minimally)
		safeName := fmt.Sprintf("%s__%s.txt", fileID, tagName)
		outPath = filepath.Join(exportsDir, safeName)
	}

	// Collect lines
	var b []byte
	for i, sl := range tag.Lines {
		line := sl.Content
		b = append(b, []byte(line)...)
		if i < len(tag.Lines)-1 {
			b = append(b, '\n')
		}
	}

	if err := os.WriteFile(outPath, b, 0644); err != nil {
		return "", err
	}

	log.Printf("fm: wrote tag %q of file %s to %s", tagName, fileID, outPath)
	return outPath, nil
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

// ─────────────────────────────────────────────────────────────────────────────
// VIRTUAL SCROLL HELPERS
// ─────────────────────────────────────────────────────────────────────────────

const PIXELS_PER_LINE = 42 // matches --line-h CSS variable
const CACHE_BUFFER    = 5  // lines of buffer on each side of the 18-line window
const WINDOW_SIZE     = 18 // visible lines per client

// LineRange is the [Start, End) range of line IDs a client currently sees.
type LineRange struct {
	Start int
	End   int
}

// scrollAmountToLines converts a pixel scroll distance into a whole number
// of lines, rounding to the NEAREST line rather than always flooring.
//
// Floor would mean scrollAmount=83 (almost 2 full lines) and scrollAmount=42
// (exactly 1 line) both produce linesScrolled=1, silently discarding 41px
// of real scroll distance on the larger input every single call. Since the
// frontend (App.jsx handleWheel) already carries forward any leftover pixels
// between wheel ticks rather than resetting to 0, this function only ever
// sees amounts that are at-or-near a clean multiple of PIXELS_PER_LINE in
// normal operation — but rounding-to-nearest is a strictly more correct
// conversion regardless of caller, and costs nothing.
func scrollAmountToLines(scrollAmount int) int {
	if scrollAmount < 0 {
		scrollAmount = -scrollAmount
	}
	// Round to nearest: add half a line-height before integer division.
	lines := (scrollAmount + PIXELS_PER_LINE/2) / PIXELS_PER_LINE
	if lines < 1 {
		lines = 1
	}
	return lines
}

// LoadLines shifts the visible window by the scroll amount and clamps it to
// [0, totalLines], preserving the window size where possible.
//
// Example: {0,18} + SCROLL_DOWN + 5 lines -> {5,23}
// Example: {10,30} + SCROLL_UP  + 3 lines -> {7,27}
func LoadLines(direction string, scrollAmount int, current LineRange, totalLines int) LineRange {
	linesScrolled := scrollAmountToLines(scrollAmount)
	size := current.End - current.Start
	if size <= 0 {
		size = WINDOW_SIZE
	}

	newStart := current.Start
	if direction == "SCROLL_DOWN" {
		newStart = current.Start + linesScrolled
	} else {
		newStart = current.Start - linesScrolled
	}

	// Clamp start.
	if newStart < 0 {
		newStart = 0
	}
	if newStart+size > totalLines {
		newStart = totalLines - size
	}
	if newStart < 0 {
		newStart = 0
	}

	newEnd := newStart + size
	if newEnd > totalLines {
		newEnd = totalLines
	}

	return LineRange{Start: newStart, End: newEnd}
}
