// models/models.go
package models

import "time"

// ─────────────────────────────────────────────────────────────────────────────
// USER AND PERMISSIONS
// ─────────────────────────────────────────────────────────────────────────────

type User struct {
	ID       string `json:"id"`
	Username string `json:"username"`
}

type Permission struct {
	CanRead        bool `json:"canRead"`
	CanWrite       bool `json:"canWrite"`
	CanLock        bool `json:"canLock"`
	CanForceUnlock bool `json:"canForceUnlock"`
	CanInvite      bool `json:"canInvite"`
}

func HeadPermission() Permission {
	return Permission{CanRead: true, CanWrite: true, CanLock: true, CanForceUnlock: true, CanInvite: true}
}
func WriterPermission() Permission {
	return Permission{CanRead: true, CanWrite: true, CanLock: true}
}
func ReaderPermission() Permission {
	return Permission{CanRead: true}
}

type LineLock struct {
	LockedBy  string    `json:"lockedBy"`
	Username  string    `json:"username"`
	ExpiresAt time.Time `json:"expiresAt"`
}

func (l *LineLock) IsExpired() bool {
	return time.Now().After(l.ExpiresAt)
}

// QueueEntry represents a waiter in the per-line lock queue.
type QueueEntry struct {
	UserID   string `json:"userId"`
	Username string `json:"username"`
	Position int    `json:"position"` // 1-based rank in queue
}

// Line is a single editable row within a file.
type Line struct {
	ID              int          `json:"id"`
	Content         string       `json:"content"`
	Version         int          `json:"version"`
	Lock            *LineLock    `json:"lock"`
	Queue           []QueueEntry `json:"queue"` // waiters; empty when no contention
	OriginalContent string       `json:"-"`     // never sent to client; used for diff

}

// ─────────────────────────────────────────────────────────────────────────────
// FILE
// ─────────────────────────────────────────────────────────────────────────────

type File struct {
	ID          string                `json:"id"`
	Name        string                `json:"name"`
	HeadUserID  string                `json:"headUserId"`
	Lines       []*Line               `json:"lines"`
	Tags        []*FileTag            `json:"tags"`
	OnDiskPath  string                `json:"onDiskPath,omitempty"`
	Permissions map[string]Permission `json:"permissions"`
}

// ─────────────────────────────────────────────────────────────────────────────
// SNAPSHOTS AND TAGS
// ─────────────────────────────────────────────────────────────────────────────

type LineSnapshot struct {
	ID      int    `json:"id"`
	Content string `json:"content"`
	Version int    `json:"version"`
}

type FileTag struct {
	Name      string          `json:"name"`
	CreatedBy string          `json:"createdBy"`
	CreatedAt time.Time       `json:"createdAt"`
	Lines     []*LineSnapshot `json:"lines"`
}

// ─────────────────────────────────────────────────────────────────────────────
// WEBSOCKET EVENT TYPES
// ─────────────────────────────────────────────────────────────────────────────

type EventType string

const (
	// Client → Server
	EvtLockLine    EventType = "LOCK_LINE"
	EvtUnlockLine  EventType = "UNLOCK_LINE"
	EvtUpdateLine  EventType = "UPDATE_LINE"
	EvtCreateTag   EventType = "CREATE_TAG"
	EvtForceUnlock EventType = "FORCE_UNLOCK"
	EvtInviteUser  EventType = "INVITE_USER"
	EvtRemoveUser  EventType = "REMOVE_USER"
	EvtRenewLock   EventType = "RENEW_LOCK"
	EvtAddLine     EventType = "ADD_LINE"
	EvtRemoveLine  EventType = "REMOVE_LINE"
	// Tag write request (client -> server)
	EvtWriteTagToFile EventType = "WRITE_TAG_TO_FILE"

	// Server → Client
	EvtLineLocked      EventType = "LINE_LOCKED"
	EvtLineUnlocked    EventType = "LINE_UNLOCKED"
	EvtLineUpdated     EventType = "LINE_UPDATED"
	EvtTagCreated      EventType = "TAG_CREATED"
	EvtUserJoined      EventType = "USER_JOINED"
	EvtUserRemoved     EventType = "USER_REMOVED"
	EvtLockExpired     EventType = "LOCK_EXPIRED"
	EvtError           EventType = "ERROR"
	EvtInit            EventType = "INIT"
	EvtQueuedForLock   EventType = "QUEUED_FOR_LOCK"
	EvtLockQueueUpdate EventType = "LOCK_QUEUE_UPDATE" //broadcast queue state to all
	EvtLineAdded       EventType = "LINE_ADDED"        //broadcast when line is inserted
	EvtLineRemoved     EventType = "LINE_REMOVED"      //broadcast when line is removed
	EvtTagWritten      EventType = "TAG_WRITTEN"
)

// ─────────────────────────────────────────────────────────────────────────────
// EVENT ENVELOPE
// ─────────────────────────────────────────────────────────────────────────────

type Event struct {
	Type    EventType   `json:"type"`
	FileID  string      `json:"fileId"`
	UserID  string      `json:"userId"`
	Payload interface{} `json:"payload"`
}

type ChangeRecord struct {
	LineID     int       `json:"lineId"`
	UserID     string    `json:"userId"`
	Username   string    `json:"username"`
	Timestamp  time.Time `json:"timestamp"`
	OldContent string    `json:"oldContent"` // what was there before
	NewContent string    `json:"newContent"` // what the user wrote
	Version    int       `json:"version"`    // the version this produced
}

type ReviewDecision struct {
	LineID int  `json:"lineId"`
	Keep   bool `json:"keep"` // true = keep newContent, false = revert to oldContent
}

// PayloadHistory is returned by GET /history.
type PayloadHistory struct {
	FileID  string          `json:"fileId"`
	Changes []*ChangeRecord `json:"changes"`
}

// PayloadApplyReview is the POST /applyReview request body.
type PayloadApplyReview struct {
	FileID    string           `json:"fileId"`
	TagName   string           `json:"tagName"`
	Decisions []ReviewDecision `json:"decisions"`
}

// ─────────────────────────────────────────────────────────────────────────────
// PAYLOAD TYPES
// ─────────────────────────────────────────────────────────────────────────────

type PayloadLockLine struct {
	LineID int `json:"lineId"`
}

type PayloadUpdateLine struct {
	LineID  int    `json:"lineId"`
	Content string `json:"content"`
	Version int    `json:"version"`
}

type PayloadCreateTag struct {
	TagName string `json:"tagName"`
}

type PayloadWriteTagToFile struct {
	TagName string `json:"tagName"`
}

type PayloadTagWritten struct {
	TagName string `json:"tagName"`
	Path    string `json:"path"`
}

type PayloadInviteUser struct {
	Username string `json:"username"`
	Role     string `json:"role"`
}

type PayloadRemoveUser struct {
	TargetUserID string `json:"targetUserId"`
}

// PayloadAddLine: insert a blank line after AfterID.
// AfterID = -1 means prepend before line 0.
type PayloadAddLine struct {
	AfterID int `json:"afterId"`
}

type PayloadLineRemoved struct {
	RemovedID int     `json:"removedId"` // the line that was deleted
	AllLines  []*Line `json:"allLines"`  // full updated line list
}

// PayloadLineLocked: broadcast when the lock is granted (queue winner or free line).
type PayloadLineLocked struct {
	LineID   int    `json:"lineId"`
	LockedBy string `json:"lockedBy"`
	Username string `json:"username"`
}

type PayloadLineUnlocked struct {
	LineID int `json:"lineId"`
}

type PayloadLineUpdated struct {
	LineID  int    `json:"lineId"`
	Content string `json:"content"`
	Version int    `json:"version"`
}

type PayloadLockExpired struct {
	LineID int `json:"lineId"`
}

// PayloadQueuedForLock: sent only to the requesting user when they didn't win
// the random draw and were placed in the queue instead.
type PayloadQueuedForLock struct {
	LineID   int    `json:"lineId"`
	Position int    `json:"position"` // 1 = next up, 2 = after that, …
	AheadOf  string `json:"aheadOf"`  // username of current lock holder (for display)
}

// PayloadLockQueueUpdate: broadcast to all clients whenever the queue changes
// (someone joins, someone wins, someone disconnects).
// Clients use this to render queue position badges on lines.
type PayloadLockQueueUpdate struct {
	LineID int          `json:"lineId"`
	Queue  []QueueEntry `json:"queue"`
}

// PayloadLineAdded: broadcast when a new blank line is inserted.
// All lines with ID >= InsertedAt have their IDs shifted up by one.
// Clients must re-index their local line state.
type PayloadLineAdded struct {
	InsertedAt int     `json:"insertedAt"` // new line's ID
	Line       *Line   `json:"line"`       // the new blank line
	AllLines   []*Line `json:"allLines"`   // full updated line list (simpler than client-side re-index)
}

type PayloadError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type PayloadInit struct {
	File        *File   `json:"file"`
	ActiveUsers []*User `json:"activeUsers"`
}

type PayloadUserJoined struct {
	User *User `json:"user"`
}

type PayloadTagCreated struct {
	Tag *FileTag `json:"tag"`
}
