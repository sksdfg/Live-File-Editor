// hub/hub.go
//
// The Hub is the central nervous system for WebSocket connections.
//
// CONCURRENCY MODEL:
// Every WebSocket connection spawns TWO goroutines:
//   1. readPump  — blocks on conn.ReadMessage(), handles incoming events
//   2. writePump — blocks on a per-client channel, serializes outbound writes
//
// WHY TWO GOROUTINES PER CLIENT?
// The Gorilla WebSocket library mandates that only ONE goroutine writes
// to a connection at a time. If we let multiple goroutines call
// conn.WriteMessage() simultaneously we get a data race and corrupt frames.
// The writePump serializes all sends through a buffered channel.
//
// WHY A HUB GOROUTINE?
// The Hub itself runs in its own goroutine and owns the clients map.
// Register/unregister/broadcast requests arrive via channels.
// This means the Hub never needs a mutex for the clients map —
// only one goroutine (the hub loop) ever reads or writes it.
// This is the "share memory by communicating" Go idiom.

package hub

import (
	"encoding/json"
	"log"
	"sync"
	"time"

	"collab-editor/filemanager"
	"collab-editor/linecache"
	"collab-editor/models"

	"github.com/gorilla/websocket"
)

const (
	writeWait      = 10 * time.Second    // max time to write a message
	pongWait       = 60 * time.Second    // max time between pings from client
	pingPeriod     = (pongWait * 9) / 10 // how often to send pings
	maxMessageSize = 512 * 1024          // 512KB max inbound message
)

// ─────────────────────────────────────────────────────────────────────────────
// CLIENT
// ─────────────────────────────────────────────────────────────────────────────

// Client represents a single connected WebSocket session.
// It bridges the raw WebSocket connection to the Hub.
type Client struct {
	Hub          *Hub
	Conn         *websocket.Conn
	Send         chan []byte // buffered outbound message channel
	User         *models.User
	FileID       string
	VisibleRange filemanager.LineRange   // current 18-line virtual scroll window
	Cache        *linecache.GoLineCache  // per-client cgo ring-buffer cache
	mu           sync.Mutex              // protects closed and Send channel (close safety)
	closed       bool                    // true once the Send channel has been closed
}

// SafeSend attempts to send a message without panicking if the channel is closed.
// Called from the Hub goroutine (broadcast) and from sendInit goroutines.
// The closed bool is set under mu by the Hub's Unregister case BEFORE close(c.Send),
// so the closed-check below is always safe. The recover() is defense-in-depth only —
// it should never actually fire given the closed-check, but protects the Hub's single
// goroutine from ever dying if some future code path violates the invariant.
func (c *Client) SafeSend(msg []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	defer func() {
		if r := recover(); r != nil {
			log.Printf("hub: recovered panic in SafeSend to %s: %v", c.User.Username, r)
		}
	}()
	if c.closed {
		return
	}
	select {
	case c.Send <- msg:
	default:
		// Channel buffer full — drop message. In production you'd track this.
		log.Printf("hub: dropped message to %s (buffer full)", c.User.Username)
	}
}

// Close tears down the client's per-connection cgo cache. Called from ReadPump's
// defer when the connection drops. Guarded by mu so it can never race with a
// concurrent sendRangeForClient goroutine (e.g. the initial sendInit call) that
// might still be reading/writing the cache via Get/Store/QueryRange/Evict.
func (c *Client) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Cache != nil {
		c.Cache.Destroy()
		c.Cache = nil
	}
}

// CacheSnapshot returns the client's cache pointer, or nil if the client has
// already closed. Handlers MUST use this instead of reading client.Cache
// directly, so a sendInit/sendRangeForClient goroutine racing against
// disconnect never touches freed cgo memory.
func (c *Client) CacheSnapshot() *linecache.GoLineCache {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.Cache
}

// ReadPump pumps messages from the WebSocket connection into the Hub handler.
//
// WHY GOROUTINE-PER-CLIENT:
// conn.ReadMessage() is a blocking call. If we read all connections
// in a single goroutine we'd block on a slow client and starve others.
// Each client gets its own goroutine so one slow reader never affects others.
//
// RACE CONDITION AVOIDED:
// Only this goroutine ever calls conn.ReadMessage() on this connection.
// The websocket library itself is NOT goroutine-safe for concurrent reads.
func (c *Client) ReadPump(handler func(*Client, []byte)) {
	defer func() {
		c.Close()
		c.Hub.Unregister <- c
		c.Conn.Close()
	}()

	c.Conn.SetReadLimit(maxMessageSize)
	c.Conn.SetReadDeadline(time.Now().Add(pongWait))
	c.Conn.SetPongHandler(func(string) error {
		c.Conn.SetReadDeadline(time.Now().Add(pongWait))
		return nil
	})

	for {
		_, message, err := c.Conn.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err,
				websocket.CloseGoingAway,
				websocket.CloseAbnormalClosure) {
				log.Printf("ws read error: %v", err)
			}
			break
		}
		handler(c, message)
	}
}

// WritePump pumps messages from the client's Send channel to the WebSocket.
//
// CRITICAL: Only this goroutine calls conn.WriteMessage() for this client.
// All other goroutines wanting to send must push to c.Send channel.
// This serialization is what makes the WebSocket connection safe.
func (c *Client) WritePump() {
	ticker := time.NewTicker(pingPeriod)
	defer func() {
		ticker.Stop()
		c.Conn.Close()
	}()

	for {
		select {
		case message, ok := <-c.Send:
			c.Conn.SetWriteDeadline(time.Now().Add(writeWait))
			if !ok {
				// Hub closed the channel — send a close frame.
				c.Conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			if err := c.Conn.WriteMessage(websocket.TextMessage, message); err != nil {
				return
			}

		case <-ticker.C:
			// Send a ping to detect dead connections.
			c.Conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.Conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// HUB
// ─────────────────────────────────────────────────────────────────────────────

// BroadcastMsg is the message passed into Hub.Broadcast channel.
// FileID = "" means broadcast to ALL connected clients (rare; used for global events).
type BroadcastMsg struct {
	FileID  string   // if set, only clients on this file receive it
	Exclude *Client  // if set, this client is skipped (e.g. echo suppression)
	Data    []byte
}

// clientsForFileReq is used by ClientsForFile to request a snapshot of
// connected clients for a file from the Run() goroutine.
type clientsForFileReq struct {
	FileID string
	Reply  chan []*Client
}

// Hub maintains the set of active clients and routes messages.
//
// clients is ONLY accessed by the Run() goroutine — no mutex needed there.
// But fileClients is a derived view also only accessed in Run().
type Hub struct {
	// Registered clients by user ID
	clients map[*Client]bool

	// Per-file client index for efficient broadcast
	fileClients map[string]map[*Client]bool

	// Inbound channels
	Register   chan *Client
	Unregister chan *Client
	Broadcast  chan BroadcastMsg

	// Direct send to a specific client (e.g. INIT on join)
	Direct chan DirectMsg

	// ClientsForFile request channel — safe snapshot from outside Run().
	clientsForFileReq chan clientsForFileReq
}

// DirectMsg targets a single client.
type DirectMsg struct {
	Client *Client
	Data   []byte
}

// New creates a new Hub ready to run.
func New() *Hub {
	return &Hub{
		clients:           make(map[*Client]bool),
		fileClients:       make(map[string]map[*Client]bool),
		Register:          make(chan *Client, 16),
		Unregister:        make(chan *Client, 16),
		Broadcast:         make(chan BroadcastMsg, 256),
		Direct:            make(chan DirectMsg, 64),
		clientsForFileReq: make(chan clientsForFileReq, 16),
	}
}

// Run is the Hub's main event loop. It MUST run in its own goroutine.
//
// WHY A SINGLE GOROUTINE OWNS THE MAP:
// Go maps are NOT goroutine-safe. Concurrent reads during a write
// causes a fatal panic ("concurrent map read and map write").
// By funneling all map access through this single goroutine,
// we avoid the need for a mutex on the clients map entirely.
// This is cleaner, deadlock-free, and often faster than mutex-guarded maps.
func (h *Hub) Run() {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("hub: FATAL recovered panic in Run(): %v — restarting loop", r)
			go h.Run() // restart so one bad event can't take the whole server down
		}
	}()
	for {
		select {

		case client := <-h.Register:
			h.clients[client] = true
			if _, ok := h.fileClients[client.FileID]; !ok {
				h.fileClients[client.FileID] = make(map[*Client]bool)
			}
			h.fileClients[client.FileID][client] = true
			log.Printf("hub: %s joined file %s (%d total on file)",
				client.User.Username, client.FileID,
				len(h.fileClients[client.FileID]))

		case client := <-h.Unregister:
			if _, ok := h.clients[client]; ok {
				delete(h.clients, client)
				if fc, ok := h.fileClients[client.FileID]; ok {
					delete(fc, client)
					if len(fc) == 0 {
						delete(h.fileClients, client.FileID)
					}
				}
				// Mark closed BEFORE closing the channel so SafeSend
				// can never race into a "send on closed channel" panic.
				client.mu.Lock()
				client.closed = true
				client.mu.Unlock()
				close(client.Send)
				log.Printf("hub: %s left file %s", client.User.Username, client.FileID)
			}

		case msg := <-h.Broadcast:
			targets := h.fileClients[msg.FileID]
			for client := range targets {
				if client == msg.Exclude {
					continue
				}
				client.SafeSend(msg.Data)
			}

		case dm := <-h.Direct:
			dm.Client.SafeSend(dm.Data)

		case req := <-h.clientsForFileReq:
			// Build a snapshot slice of clients on this file.
			fc := h.fileClients[req.FileID]
			snapshot := make([]*Client, 0, len(fc))
			for c := range fc {
				snapshot = append(snapshot, c)
			}
			req.Reply <- snapshot
		}
	}
}

// ClientsForFile returns a snapshot of all clients currently connected to a file.
// Safe to call from any goroutine — sends a request into Run() and waits for reply.
func (h *Hub) ClientsForFile(fileID string) []*Client {
	reply := make(chan []*Client, 1)
	h.clientsForFileReq <- clientsForFileReq{FileID: fileID, Reply: reply}
	return <-reply
}

// ActiveUsersOnFile returns a snapshot of users currently connected to a file.
// Called from handlers — safe because it sends a request into the Hub's channel
// and waits for response... but for simplicity we expose a separate mutex-protected
// read helper below instead of adding reply channels.
//
// DESIGN CHOICE: Rather than adding request-reply channels to the Hub
// (which complicates it), we maintain a separate concurrent-safe user index
// in FileManager. The Hub only does routing; FileManager tracks presence.

// BroadcastEvent is a convenience wrapper that marshals an Event and broadcasts it.
func (h *Hub) BroadcastEvent(fileID string, exclude *Client, evt models.Event) {
	data, err := json.Marshal(evt)
	if err != nil {
		log.Printf("hub: failed to marshal event: %v", err)
		return
	}
	h.Broadcast <- BroadcastMsg{FileID: fileID, Exclude: exclude, Data: data}
}

// DirectEvent sends a marshalled event to a single client.
func (h *Hub) DirectEvent(client *Client, evt models.Event) {
	data, err := json.Marshal(evt)
	if err != nil {
		log.Printf("hub: failed to marshal direct event: %v", err)
		return
	}
	h.Direct <- DirectMsg{Client: client, Data: data}
}
