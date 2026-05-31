// src/hooks/useWebSocket.js
//
// Central state manager. All server events drive React state.
//
// NEW STATE:
//   lineQueues  — Map<lineId, QueueEntry[]>  — who is waiting per line
//   myQueuePos  — Map<lineId, number>        — my position in each queue I'm in
//
// NEW EVENT HANDLERS:
//   QUEUED_FOR_LOCK   — I didn't win; record my queue position
//   LOCK_QUEUE_UPDATE — broadcast queue state; update lineQueues for all clients
//   LINE_ADDED        — server inserted a new line; replace full line array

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

  const lockTimers    = useRef({});
  const [pendingRenewals, setPendingRenewals] = useState(new Set());

  // ── Immutable line updater ────────────────────────────────────────────────
  const updateLineInState = useCallback((lineId, updater) => {
    setFile((prev) => {
      if (!prev) return prev;
      return { ...prev, lines: prev.lines.map((l) => l.id === lineId ? updater(l) : l) };
    });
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
      wsService.on('INIT', (evt) => {
        const { file: f, activeUsers: au } = evt.payload;
        setFile(f);
        setActiveUsers(au || []);
        setConnectionStatus('connected');
        setError(null);
        // Re-hydrate queue state from INIT lines.
        const qm = new Map();
        (f.lines || []).forEach((l) => { qm.set(l.id, l.queue || []); });
        setLineQueues(qm);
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
      // Server sends the complete updated line array after insertion.
      // We replace the whole lines array — no client-side index arithmetic.
      wsService.on('LINE_ADDED', (evt) => {
        const { allLines } = evt.payload;
        setFile((prev) => prev ? { ...prev, lines: allLines } : prev);
        // Re-build queue map for the new line set.
        setLineQueues((prev) => {
          const next = new Map(prev);
          allLines.forEach((l) => { if (!next.has(l.id)) next.set(l.id, []); });
          return next;
        });
      }),

      // ── LINE_REMOVED ──────────────────────────────────────────────────────
      // Server sends the complete updated line array after deletion.
      // We replace the whole lines array and clean up state for removed lines.
      wsService.on('LINE_REMOVED', (evt) => {
        const { removedId, allLines } = evt.payload;
        setFile((prev) => prev ? { ...prev, lines: allLines } : prev);
        // Clean up queue state for removed line.
        setLineQueues((prev) => { const next = new Map(prev); next.delete(removedId); return next; });
        setMyQueuePos((prev) => { const next = new Map(prev); next.delete(removedId); return next; });
        setMyLocks((prev) => { const n = new Set(prev); n.delete(removedId); return n; });
        cancelLockPrompt(removedId);
      }),

      // ── TAG_CREATED ───────────────────────────────────────────────────────
      wsService.on('TAG_CREATED', (evt) => {
        setFile((prev) => prev ? { ...prev, tags: [...prev.tags, evt.payload.tag] } : prev);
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
  };
}
