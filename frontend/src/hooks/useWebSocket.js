// useWebSocket hook: central state manager for server events
//
// Virtual scroll changes:
//   - `file.lines` is no longer populated (Lines is json:"-" on server).
//   - Instead, `visibleLines` holds the 18-line window sent via RANGE_UPDATED.
//   - `visibleRange` tracks {start, end} of the current window.
//   - LINE_ADDED / LINE_REMOVED update file.totalLines and call refreshRange().
import { useState, useEffect, useCallback, useRef } from 'react';
import { wsService } from '../services/websocket.js';

export function useWebSocket(fileId, userId, username) {
  const [connectionStatus, setConnectionStatus] = useState('disconnected');
  const [file, setFile] = useState(null);
  const [activeUsers, setActiveUsers] = useState([]);
  const [myLocks, setMyLocks]   = useState(new Set());       // Set<lineId> I hold
  const [myQueuePos, setMyQueuePos] = useState(new Map());   // lineId → my queue pos
  const [lineQueues, setLineQueues] = useState(new Map());   // lineId → QueueEntry[]
  const [error, setError] = useState(null);
  const [lockNotification, setLockNotification] = useState(null); // {lineId, message}
  const queuedRef = useRef(new Set()); // track lines where *I* am queued

  // Virtual scroll state
  const [visibleLines, setVisibleLines] = useState([]);
  const [visibleRange, setVisibleRange] = useState({ start: 0, end: 18 });

  const lockTimers    = useRef({});
  const [pendingRenewals, setPendingRenewals] = useState(new Set());

  // ── Immutable line updater — operates on visibleLines ────────────────────
  const updateLineInState = useCallback((lineId, updater) => {
    setVisibleLines(prev => prev.map(l => l.id === lineId ? updater(l) : l));
  }, []);

  // ── Lock renewal prompt ───────────────────────────────────────────────────
  const scheduleLockPrompt = useCallback((lineId) => {
    clearTimeout(lockTimers.current[lineId]);
    lockTimers.current[lineId] = setTimeout(() => {
      setPendingRenewals((prev) => new Set([...prev, lineId]));
    }, 12000);
  }, []);

  const cancelLockPrompt = useCallback((lineId) => {
    clearTimeout(lockTimers.current[lineId]);
    delete lockTimers.current[lineId];
    setPendingRenewals((prev) => { const n = new Set(prev); n.delete(lineId); return n; });
  }, []);

  const confirmRenewal = useCallback((lineId) => {
    wsService.renewLock(lineId);
    cancelLockPrompt(lineId);
    scheduleLockPrompt(lineId);
  }, [cancelLockPrompt, scheduleLockPrompt]);

  const denyRenewal = useCallback((lineId) => {
    wsService.unlockLine(lineId);
    cancelLockPrompt(lineId);
    setMyLocks((prev) => { const n = new Set(prev); n.delete(lineId); return n; });
  }, [cancelLockPrompt]);

  // ── Queue helpers ─────────────────────────────────────────────────────────
  const applyQueueUpdate = useCallback((lineId, queue) => {
    // Update the full queue for this line (shown to all clients).
    setLineQueues((prev) => {
      const next = new Map(prev);
      next.set(lineId, queue);
      return next;
    });
    // Update MY position in this queue.
    setMyQueuePos((prev) => {
      const next = new Map(prev);
      const myEntry = queue.find((e) => e.userId === userId);
      if (myEntry) {
        next.set(lineId, myEntry.position);
      } else {
        next.delete(lineId);
      }
      return next;
    });
  }, [userId]);

  // ── WebSocket event wiring ────────────────────────────────────────────────
  useEffect(() => {
    if (!fileId || !userId || !username) return;

    wsService.connect(fileId, userId, username);

    const unsubs = [
      wsService.on('_connected',    () => setConnectionStatus('connected')),
      wsService.on('_disconnected', () => setConnectionStatus('disconnected')),
      wsService.on('_error',        () => setConnectionStatus('disconnected')),

      // ── INIT ──────────────────────────────────────────────────────────────
      // f.lines is undefined (json:"-"); we get content via RANGE_UPDATED.
      wsService.on('INIT', (evt) => {
        const { file: f, activeUsers: au } = evt.payload;
        setFile(f);
        setActiveUsers(au || []);
        setConnectionStatus('connected');
        setError(null);
        // lineQueues will be populated from the first RANGE_UPDATED.
      }),

      // ── RANGE_UPDATED ─────────────────────────────────────────────────────
      // Server sends this after INIT, after scroll, and after add/remove line.
      wsService.on('RANGE_UPDATED', (evt) => {
        const { start, end, lines } = evt.payload;
        setVisibleLines(lines || []);
        setVisibleRange({ start, end });
        // Rebuild queue map from visible lines.
        setLineQueues((prev) => {
          const next = new Map(prev);
          (lines || []).forEach((l) => {
            if (l.queue && l.queue.length > 0) next.set(l.id, l.queue);
            else if (!next.has(l.id)) next.set(l.id, []);
          });
          return next;
        });
      }),

      // ── LINE_LOCKED ───────────────────────────────────────────────────────
      // Fired when ANY user wins a lock (direct grant or queue promotion).
      wsService.on('LINE_LOCKED', (evt) => {
        const { lineId, lockedBy, username: lockedByName } = evt.payload;
        updateLineInState(lineId, (l) => ({
          ...l,
          lock: { lockedBy, username: lockedByName, expiresAt: new Date(Date.now() + 15000).toISOString() },
        }));
        if (lockedBy === userId) {
          const wasQueued = queuedRef.current.has(lineId);
          setMyLocks((prev) => new Set([...prev, lineId]));
          // If I was in the queue, I'm no longer queued.
          setMyQueuePos((prev) => { const n = new Map(prev); n.delete(lineId); return n; });
          // Clear queued marker for this line
          queuedRef.current.delete(lineId);
          scheduleLockPrompt(lineId);

          // Show notification if I was promoted from queue
          if (wasQueued) {
            console.log('[WS] promoted from queue to lock on line', lineId);
            setLockNotification({ lineId });
          }
        }
      }),

      // ── LINE_UNLOCKED ─────────────────────────────────────────────────────
      wsService.on('LINE_UNLOCKED', (evt) => {
        const { lineId } = evt.payload;
        updateLineInState(lineId, (l) => ({ ...l, lock: null }));
        setMyLocks((prev) => { const n = new Set(prev); n.delete(lineId); return n; });
        cancelLockPrompt(lineId);
      }),

      // ── LINE_UPDATED ──────────────────────────────────────────────────────
      wsService.on('LINE_UPDATED', (evt) => {
        const { lineId, content, version } = evt.payload;
        updateLineInState(lineId, (l) => ({ ...l, content, version }));
      }),

      // ── LOCK_EXPIRED ──────────────────────────────────────────────────────
      wsService.on('LOCK_EXPIRED', (evt) => {
        const { lineId } = evt.payload;
        updateLineInState(lineId, (l) => ({ ...l, lock: null }));
        setMyLocks((prev) => { const n = new Set(prev); n.delete(lineId); return n; });
        cancelLockPrompt(lineId);
      }),

      // ── QUEUED_FOR_LOCK ───────────────────────────────────────────────────
      // Sent ONLY to me when I requested a locked line and was enqueued.
      wsService.on('QUEUED_FOR_LOCK', (evt) => {
        const { lineId, position } = evt.payload;
        setMyQueuePos((prev) => { const n = new Map(prev); n.set(lineId, position); return n; });
        // Mark that I am queued for this line
        queuedRef.current.add(lineId);
      }),

      // ── LOCK_QUEUE_UPDATE ─────────────────────────────────────────────────
      // Broadcast to ALL clients whenever the queue for a line changes.
      // This is how every client knows how many people are waiting.
      wsService.on('LOCK_QUEUE_UPDATE', (evt) => {
        const { lineId, queue } = evt.payload;
        applyQueueUpdate(lineId, queue);
        // Keep queuedRef in sync: if I'm present in queue, mark it; otherwise clear
        const iAmInQueue = (queue || []).find((e) => e.userId === userId);
        if (iAmInQueue) queuedRef.current.add(lineId); else queuedRef.current.delete(lineId);
      }),

      // ── LINE_ADDED ────────────────────────────────────────────────────────
      // Update totalLines; server will send RANGE_UPDATED to refresh the window.
      wsService.on('LINE_ADDED', (evt) => {
        const { totalLines } = evt.payload;
        setFile((prev) => prev ? { ...prev, totalLines } : prev);
        // Request fresh window — server sends RANGE_UPDATED automatically,
        // but call refreshRange as a safety net in case we miss it.
        wsService.refreshRange();
      }),

      // ── LINE_REMOVED ──────────────────────────────────────────────────────
      // Update totalLines; clean up state for the removed line ID.
      wsService.on('LINE_REMOVED', (evt) => {
        const { removedId, totalLines } = evt.payload;
        setFile((prev) => prev ? { ...prev, totalLines } : prev);
        // Clean up queue state for removed line.
        setLineQueues((prev) => { const next = new Map(prev); next.delete(removedId); return next; });
        setMyQueuePos((prev) => { const next = new Map(prev); next.delete(removedId); return next; });
        setMyLocks((prev) => { const n = new Set(prev); n.delete(removedId); return n; });
        cancelLockPrompt(removedId);
        wsService.refreshRange();
      }),

      // ── TAG_CREATED ───────────────────────────────────────────────────────
      wsService.on('TAG_CREATED', (evt) => {
        setFile((prev) => prev ? { ...prev, tags: [...(prev.tags || []), evt.payload.tag] } : prev);
      }),

      // ── USER_JOINED / USER_REMOVED ────────────────────────────────────────
      wsService.on('USER_JOINED', (evt) => {
        const { user } = evt.payload;
        setActiveUsers((prev) => prev.some((u) => u.id === user.id) ? prev : [...prev, user]);
      }),
      wsService.on('USER_REMOVED', (evt) => {
        const removedId = evt.payload?.userId;
        if (removedId) setActiveUsers((prev) => prev.filter((u) => u.id !== removedId));
      }),

      // ── ERROR ─────────────────────────────────────────────────────────────
      wsService.on('ERROR', (evt) => {
        setError(`${evt.payload.code}: ${evt.payload.message}`);
        setTimeout(() => setError(null), 5000);
      }),
    ];

    return () => {
      unsubs.forEach((fn) => fn());
      wsService.disconnect();
      Object.values(lockTimers.current).forEach(clearTimeout);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [fileId, userId, username]);

  return {
    connectionStatus,
    file,
    activeUsers,
    myLocks,
    myQueuePos,
    lineQueues,
    error,
    pendingRenewals,
    confirmRenewal,
    denyRenewal,
    lockNotification,
    dismissNotification: () => setLockNotification(null),
    visibleLines,
    visibleRange,
  };
}
