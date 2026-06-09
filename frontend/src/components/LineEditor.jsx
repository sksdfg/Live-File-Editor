// LineEditor: renders a single editable line and its action buttons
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
  // 'yes' | 'no' — which renewal button is currently highlighted
  const [renewalFocus, setRenewalFocus] = useState('yes');

  // Sync content when server pushes an update (while I don't hold the lock).
  useEffect(() => {
    if (!isMine) setLocalContent(line.content);
  }, [line.content, isMine]);

  // ── Renewal prompt keyboard navigation ─────────────────────────────────────
  // Only active while the prompt is visible. Cleans up automatically when it
  // closes. Arrow Left → highlight "Yes", Arrow Right → highlight "No",
  // Enter → call the highlighted action.
  useEffect(() => {
    const showingPrompt = pendingRenewal && isMine;
    if (!showingPrompt) return;

    // Reset to 'yes' each time the prompt opens.
    setRenewalFocus('yes');

    const handleKey = (e) => {
      if (e.key === 'ArrowLeft') {
        e.preventDefault();
        setRenewalFocus('yes');
      } else if (e.key === 'ArrowRight') {
        e.preventDefault();
        setRenewalFocus('no');
      } else if (e.key === 'Enter') {
        e.preventDefault();
        if (renewalFocus === 'yes') {
          onConfirmRenewal(line.id);
        } else {
          onDenyRenewal(line.id);
        }
      }
    };

    window.addEventListener('keydown', handleKey);
    return () => window.removeEventListener('keydown', handleKey);
  }, [pendingRenewal, isMine, renewalFocus, line.id, onConfirmRenewal, onDenyRenewal]);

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

  const handleLineClick = useCallback((e) => {
    const target = e.target;
    if (target.tagName === 'BUTTON') return;
    if (target.tagName === 'TEXTAREA') return;
    onToggleExpand(line.id);
  }, [line.id, onToggleExpand]);

  return (
    <div
      className={[
        'line-row',
        isLockedByOther ? 'line-locked-other' : '',
        isLockedByMe    ? 'line-locked-mine'  : '',
        amWaiting       ? 'line-queued'       : '',
      ].join(' ')}
      onClick={handleLineClick}
      onMouseEnter={() => setHovered(true)}
      onMouseLeave={() => setHovered(false)}
      style={{ cursor: 'pointer' }}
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
      {(isExpanded || isMine) && (
        <div className="line-actions">
          {isFree && !amWaiting && (
            <button className="btn btn-lock" onClick={handleLock} title="Lock this line to edit (Ctrl+L)">
              Lock
            </button>
          )}
          {isLockedByOther && !amWaiting && (
            <button className="btn btn-queue" onClick={handleLock} title="Join the queue for this line (Ctrl+Q)">
              Queue
            </button>
          )}
          {amWaiting && (
            <span className="queue-waiting-label">Waiting #{myQueuePosition}</span>
          )}
          {isLockedByMe && (
            <>
              <button className="btn btn-save" onClick={handleSave} title="Save (Ctrl+S)">Save</button>
              <button className="btn btn-unlock" onClick={handleUnlock} title="Save & unlock (Ctrl+U)">Unlock</button>
            </>
          )}
          {isLockedByOther && canForceUnlock && (
            <button className="btn btn-force" onClick={handleForceUnlock} title="Force release lock">Force</button>
          )}
        </div>
      )}

      {/* Add / Remove / Expand line buttons — visible on hover */}
      {hovered && (
        <div className="line-hover-actions">
          <button
            className="btn-add-line"
            onClick={handleAddLine}
            title={`Insert line after ${line.id + 1} (Ctrl+A)`}
          >
            +
          </button>

          <button
            className="btn-remove-line"
            onClick={handleRemoveLine}
            disabled={line.lock !== null}
            title={line.lock ? 'Cannot remove a locked line' : `Remove line ${line.id + 1} (Ctrl+R)`}
          >
            −
          </button>

          <button
            className="btn-expand-line"
            onClick={() => onToggleExpand(line.id)}
            title={isExpanded ? 'Hide action buttons (Ctrl+E)' : 'Show action buttons (Ctrl+E)'}
          >
            ⋯
          </button>
        </div>
      )}

      {/* Lock renewal prompt */}
      {pendingRenewal && isLockedByMe && (
        <div className="renewal-prompt">
          <span>Still editing this line?</span>
          <button
            className={`btn btn-yes${renewalFocus === 'yes' ? ' renewal-focused' : ''}`}
            onClick={() => onConfirmRenewal(line.id)}
          >
            Yes, keep lock
          </button>
          <button
            className={`btn btn-no${renewalFocus === 'no' ? ' renewal-focused' : ''}`}
            onClick={() => onDenyRenewal(line.id)}
          >
            No, release
          </button>
        </div>
      )}
    </div>
  );
}