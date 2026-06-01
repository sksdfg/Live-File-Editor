// src/components/LineEditor.jsx
//
// Renders one line with:
//  - Editable textarea (only when I hold the lock)
//  - Lock / Unlock / Save buttons
//  - "Locked by <user>" badge for lines held by others
//  - Queue badge: "You are #N in queue" when I'm waiting
//  - Queue depth indicator: "N waiting" visible to all clients
//  - Lock renewal prompt (12 s before 15 s expiry)
//  - "+ Line" button (appears on hover) to insert a new blank line below
//
// QUEUE DISPLAY RULES:
//  - If I hold the lock          → amber "✏️ editing" badge
//  - If another holds and I wait → blue "#N in queue" badge
//  - If another holds (no wait)  → red "🔒 username" badge
//  - If there are waiters        → grey "N in queue" pill (visible to all)
//  - If line is free             → Lock button

import React, { useState, useEffect, useCallback } from 'react';
import { wsService } from '../services/websocket.js';

export function LineEditor({
  line,
  isMine,
  canForceUnlock,
  pendingRenewal,
  onConfirmRenewal,
  onDenyRenewal,
  myQueuePosition,   // number | undefined — my position in this line's queue
  queueLength,       // number — total waiters (0 when free or just me holding)
  isExpanded,        // boolean — true if this line's actions are shown (lazy load)
  onToggleExpand,    // callback(lineId) — toggle expanded state
}) {
  const [localContent, setLocalContent] = useState(line.content);
  const [hovered, setHovered] = useState(false);

  // Sync content when server pushes an update (while I don't hold the lock).
  useEffect(() => {
    if (!isMine) setLocalContent(line.content);
  }, [line.content, isMine]);

  const isLockedByOther = line.lock !== null && !isMine;
  const isLockedByMe    = line.lock !== null && isMine;
  const isFree          = line.lock === null;
  const amWaiting       = myQueuePosition != null && myQueuePosition > 0;

  const handleLock = useCallback(() => wsService.lockLine(line.id), [line.id]);

  const handleUnlock = useCallback(() => {
    if (isLockedByMe && localContent !== line.content) {
      wsService.updateLine(line.id, localContent, line.version);
    }
    wsService.unlockLine(line.id);
  }, [isLockedByMe, localContent, line]);

  const handleSave = useCallback(() => {
    if (!isLockedByMe) return;
    wsService.updateLine(line.id, localContent, line.version);
  }, [isLockedByMe, localContent, line]);

  const handleForceUnlock = useCallback(() => wsService.forceUnlock(line.id), [line.id]);

  const handleAddLine = useCallback(() => wsService.addLine(line.id), [line.id]);

  const handleRemoveLine = useCallback(() => wsService.removeLine(line.id), [line.id]);

  const handleKeyDown = useCallback((e) => {
    if ((e.ctrlKey || e.metaKey) && e.key === 's') { e.preventDefault(); handleSave(); }
    if (e.key === 'Escape') { setLocalContent(line.content); wsService.unlockLine(line.id); }
  }, [handleSave, line.content, line.id]);

  return (
    <div
      className={[
        'line-row',
        isLockedByOther ? 'line-locked-other' : '',
        isLockedByMe    ? 'line-locked-mine'  : '',
        amWaiting       ? 'line-queued'       : '',
      ].join(' ')}
      onMouseEnter={() => setHovered(true)}
      onMouseLeave={() => setHovered(false)}
    >
      {/* Line number */}
      <span className="line-number">{line.id + 1}</span>

      {/* Content area */}
      <div className="line-content-wrap">
        <textarea
          className="line-textarea"
          value={localContent}
          onChange={(e) => setLocalContent(e.target.value)}
          onKeyDown={handleKeyDown}
          disabled={!isLockedByMe}
          rows={1}
          spellCheck={false}
        />

        {/* Lock status badges */}
        {isLockedByOther && !amWaiting && (
          <span className="lock-badge lock-badge-other">🔒 {line.lock.username}</span>
        )}
        {isLockedByOther && amWaiting && (
          <span className="lock-badge lock-badge-queued">#{myQueuePosition} in queue</span>
        )}
        {isLockedByMe && (
          <span className="lock-badge lock-badge-mine">✏️ editing</span>
        )}
      </div>

      {/* Version */}
      <span className="line-version" title="line version">v{line.version}</span>

      {/* Queue depth pill — visible to everyone when there are waiters */}
      {queueLength > 0 && (
        <span className="queue-pill" title={`${queueLength} user(s) waiting`}>
          {queueLength} waiting
        </span>
      )}

      {/* Action buttons — lazy loaded (only show when expanded or I hold the lock) */}
      {(isExpanded || isMine) ? (
        <div className="line-actions">
          {isFree && !amWaiting && (
            <button className="btn btn-lock" onClick={handleLock} title="Lock this line to edit">
              Lock
            </button>
          )}
          {isLockedByOther && !amWaiting && (
            <button className="btn btn-queue" onClick={handleLock} title="Join the queue for this line">
              Queue
            </button>
          )}
          {amWaiting && (
            <span className="queue-waiting-label">Waiting #{myQueuePosition}</span>
          )}
          {isLockedByMe && (
            <>
              <button className="btn btn-save" onClick={handleSave} title="Save (Ctrl+S)">Save</button>
              <button className="btn btn-unlock" onClick={handleUnlock} title="Save & unlock (Esc)">Unlock</button>
            </>
          )}
          {isLockedByOther && canForceUnlock && (
            <button className="btn btn-force" onClick={handleForceUnlock} title="Force release lock">Force</button>
          )}
        </div>
      ) : (
        /* Collapsed state: show a clickable expand button */
        <div className="line-actions">
          <button
            className="btn btn-expand"
            onClick={() => onToggleExpand(line.id)}
            title="Show action buttons"
          >
            ⋯
          </button>
        </div>
      )}

      {/* Add / Remove line buttons — visible on hover */}
      {hovered && (
        <div className="line-hover-actions">
          <button
            className="btn-add-line"
            onClick={handleAddLine}
            title={`Insert line after ${line.id + 1}`}
          >
            +
          </button>

          {/* '-' is disabled while the line is locked by anyone —
              you shouldn't be able to delete a line someone is editing */}
          <button
            className="btn-remove-line"
            onClick={handleRemoveLine}
            disabled={line.lock !== null}
            title={line.lock ? 'Cannot remove a locked line' : `Remove line ${line.id + 1}`}
          >
            −
          </button>
        </div>
      )}

      {/* Lock renewal prompt */}
      {pendingRenewal && isLockedByMe && (
        <div className="renewal-prompt">
          <span>Still editing this line?</span>
          <button className="btn btn-yes" onClick={() => onConfirmRenewal(line.id)}>Yes, keep lock</button>
          <button className="btn btn-no"  onClick={() => onDenyRenewal(line.id)}>No, release</button>
        </div>
      )}
    </div>
  );
}
