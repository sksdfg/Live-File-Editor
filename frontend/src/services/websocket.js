// src/services/websocket.js
//
// WebSocketService wraps the browser WebSocket API with:
//  - Named event subscriptions (subscribers map by EventType)
//  - Typed send helpers
//  - Auto-reconnect with exponential backoff
//
// WHY A SERVICE CLASS (not inline in a hook):
// Multiple components need to send events (LineEditor sends LOCK_LINE,
// TagPanel sends CREATE_TAG, etc). A shared singleton service means they
// all share one socket connection without prop-drilling.
//
// CONCURRENCY NOTE (browser):
// The browser runs JS single-threaded, so there are no race conditions
// on the subscribers map. However the WebSocket send queue is async —
// we must not call ws.send() before readyState === OPEN.

export class WebSocketService {
  constructor() {
    this.ws = null;
    this.subscribers = {}; // eventType → [callback]
    this.fileId = null;
    this.userId = null;
    this.username = null;
    this.reconnectAttempts = 0;
    this.maxReconnectAttempts = 5;
    this.reconnectTimer = null;
    this.intentionallyClosed = false;
  }

  // connect opens the WebSocket to the Go backend.
  // query params are used instead of auth headers because
  // the browser WebSocket API doesn't support custom headers.
  connect(fileId, userId, username) {
    this.fileId = fileId;
    this.userId = userId;
    this.username = username;
    this.intentionallyClosed = false;
    this._openConnection();
  }

  _openConnection() {
    const params = new URLSearchParams({
      fileId: this.fileId,
      userId: this.userId,
      username: this.username,
    });

    // In dev, Vite proxies /ws → ws://localhost:8080/ws
    const url = `ws://${window.location.host}/ws?${params}`;
    console.log('[WS] connecting to', url);

    this.ws = new WebSocket(url);

    this.ws.onopen = () => {
      console.log('[WS] connected');
      this.reconnectAttempts = 0;
      this._emit('_connected', null);
    };

    this.ws.onmessage = (e) => {
      try {
        const event = JSON.parse(e.data);
        this._emit(event.type, event);
      } catch (err) {
        console.error('[WS] parse error', err);
      }
    };

    this.ws.onerror = (e) => {
      console.error('[WS] error', e);
      this._emit('_error', e);
    };

    this.ws.onclose = () => {
      console.log('[WS] closed');
      this._emit('_disconnected', null);
      if (!this.intentionallyClosed) {
        this._scheduleReconnect();
      }
    };
  }

  _scheduleReconnect() {
    if (this.reconnectAttempts >= this.maxReconnectAttempts) {
      console.error('[WS] max reconnect attempts reached');
      return;
    }
    const delay = Math.min(1000 * Math.pow(2, this.reconnectAttempts), 30000);
    console.log(`[WS] reconnecting in ${delay}ms (attempt ${this.reconnectAttempts + 1})`);
    this.reconnectAttempts++;
    this.reconnectTimer = setTimeout(() => this._openConnection(), delay);
  }

  disconnect() {
    this.intentionallyClosed = true;
    clearTimeout(this.reconnectTimer);
    if (this.ws) {
      this.ws.close();
      this.ws = null;
    }
  }

  // send marshals and sends an event to the server.
  send(type, payload) {
    if (!this.ws || this.ws.readyState !== WebSocket.OPEN) {
      console.warn('[WS] attempted send while not connected, type=', type);
      return;
    }
    const event = {
      type,
      fileId: this.fileId,
      userId: this.userId,
      payload,
    };
    this.ws.send(JSON.stringify(event));
  }

  // on subscribes to a specific event type.
  // Returns an unsubscribe function for cleanup in useEffect.
  on(eventType, callback) {
    if (!this.subscribers[eventType]) {
      this.subscribers[eventType] = [];
    }
    this.subscribers[eventType].push(callback);
    return () => this.off(eventType, callback);
  }

  off(eventType, callback) {
    if (!this.subscribers[eventType]) return;
    this.subscribers[eventType] = this.subscribers[eventType].filter(
      (cb) => cb !== callback
    );
  }

  _emit(eventType, data) {
    const subs = this.subscribers[eventType] || [];
    subs.forEach((cb) => cb(data));
  }

  // ── Typed send helpers ───────────────────────────────────────────────────

  lockLine(lineId) {
    this.send('LOCK_LINE', { lineId });
  }

  unlockLine(lineId) {
    this.send('UNLOCK_LINE', { lineId });
  }

  forceUnlock(lineId) {
    this.send('FORCE_UNLOCK', { lineId });
  }

  updateLine(lineId, content, version) {
    this.send('UPDATE_LINE', { lineId, content, version });
  }

  renewLock(lineId) {
    this.send('RENEW_LOCK', { lineId });
  }

  createTag(tagName) {
    this.send('CREATE_TAG', { tagName });
  }

  writeTagToFile(tagName) {
    this.send('WRITE_TAG_TO_FILE', { tagName });
  }

  inviteUser(username, role) {
    this.send('INVITE_USER', { username, role });
  }

  removeUser(targetUserId) {
    this.send('REMOVE_USER', { targetUserId });
  }

  // addLine inserts a blank line after afterId (-1 = prepend).
  addLine(afterId) {
    this.send('ADD_LINE', { afterId });
  }

  removeLine(lineId) {
    this.send('REMOVE_LINE', { removedId: lineId });
  }

  // ── Virtual scroll helpers ───────────────────────────────────────────────

  scrollDown(scrollAmount) {
    this.send('SCROLL_DOWN', { scrollAmount });
  }

  scrollUp(scrollAmount) {
    this.send('SCROLL_UP', { scrollAmount });
  }

  refreshRange() {
    this.send('REFRESH_RANGE', {});
  }

}

// Singleton export — one socket for the entire app.
export const wsService = new WebSocketService();
