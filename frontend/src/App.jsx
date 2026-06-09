import React, { useState, useCallback, useMemo, useRef, useEffect } from 'react';
import { useWebSocket } from './hooks/useWebSocket.js';
import { LineEditor } from './components/LineEditor.jsx';
import { UserPresence } from './components/UserPresence.jsx';
import { TagPanel } from './components/TagPanel.jsx';
import { LockNotification } from './components/LockNotification.jsx';
import { KeyboardShortcuts } from './components/KeyboardShortcuts.jsx';
import { wsService } from './services/websocket.js';

// ── Login ─────────────────────────────────────────────────────────────────────

function LoginScreen({ onJoin }) {
  const [username, setUsername]   = useState('');
  const [fileId, setFileId]       = useState('file-1');
  const [selectedFile, setSelectedFile] = useState(null);
  const [uploading, setUploading] = useState(false);
  const [uploadError, setUploadError] = useState('');

  const handleSubmit = async (e) => {
    e.preventDefault();
    if (!username.trim()) return;

    const resolvedFileId = fileId.trim() || 'file-1';

    // If user picked a file, upload it first, then open the WS
    if (selectedFile) {
      setUploading(true);
      setUploadError('');
      try {
        const form = new FormData();
        form.append('file',   selectedFile);
        form.append('fileId', resolvedFileId);
        form.append('userId', username.trim());

        console.log('[Login] Uploading file:', selectedFile.name, 'to fileId:', resolvedFileId);
        const res = await fetch('/upload', { method: 'POST', body: form });
        
        if (!res.ok) {
          const errorText = await res.text();
          console.error('[Login] Upload failed:', res.status, errorText);
          throw new Error(`Upload failed (${res.status}): ${errorText}`);
        }
        
        const uploadResp = await res.json();
        console.log('[Login] Upload successful:', uploadResp);
        
        // Small delay to let the backend finish processing
        await new Promise(resolve => setTimeout(resolve, 100));
      } catch (err) {
        console.error('[Login] Upload error:', err);
        setUploadError(err.message);
        setUploading(false);
        return;
      }
      setUploading(false);
    }

    console.log('[Login] Joining session:', resolvedFileId, username);
    onJoin(resolvedFileId, username.trim(), username.trim());
  };

  return (
    <div className="login-screen">
      <div className="login-card">
        <div className="login-logo">⚡</div>
        <h1 className="login-title">Collab Editor</h1>
        <p className="login-sub">Pessimistic locking · Lock queue · Real-time sync</p>

        <form onSubmit={handleSubmit} className="login-form">
          <label className="field-label">Username</label>
          <input
            className="input"
            value={username}
            onChange={(e) => setUsername(e.target.value)}
            placeholder="alice"
            autoFocus required
          />

          <label className="field-label">File ID</label>
          <input
            className="input"
            value={fileId}
            onChange={(e) => setFileId(e.target.value)}
            placeholder="file-1"
          />

          {/* File upload — optional. If omitted, server uses demo content */}
          <label className="field-label">
            Upload file <span className="field-optional"></span>
          </label>
          <label className="file-drop-zone">
            <input
              type="file"
              accept=".txt,.go,.js,.py,.md,.c,.cpp,.java,.ts,.jsx,.rs"
              onChange={(e) => setSelectedFile(e.target.files[0] || null)}
              style={{ display: 'none' }}
            />
            {selectedFile
              ? <span className="file-chosen">📄 {selectedFile.name}</span>
              : <span className="file-placeholder">Click to choose a file</span>
            }
          </label>
          {selectedFile && (
            <button
              type="button"
              className="btn btn-remove"
              onClick={() => setSelectedFile(null)}
            >
              ✕ Remove file
            </button>
          )}

          {uploadError && <p className="upload-error">{uploadError}</p>}

          <button className="btn btn-join" type="submit" disabled={uploading}>
            {uploading ? 'Uploading…' : 'Join →'}
          </button>
        </form>
      </div>
    </div>
  );
}

// ── Status bar ────────────────────────────────────────────────────────────────

function StatusBar({ status, error, filename }) {
  return (
    <div className="status-bar">
      <span className="file-name">{filename || '...'}</span>
      <div className="status-right">
        {error && <span className="status-error">{error}</span>}
        <span className={`status-dot status-dot-${status}`} />
        <span className="status-text">{status}</span>
      </div>
    </div>
  );
}

// ── Editor ────────────────────────────────────────────────────────────────────

function Editor({ fileId, userId, username }) {
  const linesContainerRef = useRef(null);
  const [expandedLineId, setExpandedLineId] = useState(null); // lazy load: which line's actions are shown
  const [focusedLineId, setFocusedLineId] = useState(null); // keyboard navigation: which line is focused
  
  const {
    connectionStatus, file, activeUsers,
    myLocks, myQueuePos, lineQueues,
    error, pendingRenewals, confirmRenewal, denyRenewal,
    lockNotification, dismissNotification,
  } = useWebSocket(fileId, userId, username);

  const myPerms = useMemo(
    () => file?.permissions?.[userId] || {},
    [file, userId]
  );

  const handlePrependLine = useCallback(() => wsService.addLine(-1), []);

  const handleToggleLineExpand = useCallback((lineId) => {
    setExpandedLineId((prev) => prev === lineId ? null : lineId);
  }, []);

  const handleGoToLockedLine = useCallback((lineId) => {
    if (!linesContainerRef.current) return;
    
    // Find the line element and scroll it into view
    const lineElement = linesContainerRef.current.querySelector(`[data-line-id="${lineId}"]`);
    if (lineElement) {
      lineElement.scrollIntoView({ behavior: 'smooth', block: 'center' });
      // Optional: add a brief highlight effect
      lineElement.style.animation = 'none';
      setTimeout(() => {
        lineElement.style.animation = 'lineHighlight 0.6s ease-out';
      }, 10);
    }
    
    dismissNotification();
  }, [dismissNotification]);

  // Keyboard shortcuts handler
  useEffect(() => {
    const handleKeyDown = (e) => {
      if (!file || !file.lines || file.lines.length === 0) return;

      const key = e.key.toUpperCase();

      // Arrow key navigation (Up/Down) — no modifier key needed
      if (e.key === 'ArrowUp' || e.key === 'ArrowDown') {
        e.preventDefault();
        
        let nextLineId;
        if (focusedLineId === null) {
          // If no line focused, start with first line
          nextLineId = file.lines[0].id;
        } else {
          const currentIndex = file.lines.findIndex(line => line.id === focusedLineId);
          if (e.key === 'ArrowUp') {
            nextLineId = currentIndex > 0 ? file.lines[currentIndex - 1].id : file.lines[currentIndex].id;
          } else {
            nextLineId = currentIndex < file.lines.length - 1 ? file.lines[currentIndex + 1].id : file.lines[currentIndex].id;
          }
        }
        
        setFocusedLineId(nextLineId);
        setExpandedLineId(nextLineId); // Auto-expand the focused line
        
        // Scroll the focused line into view
        setTimeout(() => {
          const lineElement = linesContainerRef.current?.querySelector(`[data-line-id="${nextLineId}"]`);
          if (lineElement) {
            lineElement.scrollIntoView({ behavior: 'smooth', block: 'center' });
          }
        }, 0);
        return;
      }

      // F2: focus/edit the current line (keyboard-only). This should work
      // without Ctrl/Cmd so users can jump into edit mode quickly.
      if (e.key === 'F2') {
        e.preventDefault();
        const currentLineId = focusedLineId !== null ? focusedLineId : expandedLineId;
        if (!currentLineId) return;
        const currentLine = file.lines.find(line => line.id === currentLineId);
        // Set focus / expand immediately so UI shows editing affordances
        setFocusedLineId(currentLineId);
        setExpandedLineId(currentLineId);

        // If the line is unlocked, request a lock so the user can edit.
        if (currentLine && currentLine.lock === null) {
          wsService.lockLine(currentLineId);
        }
        // If we already hold the lock, the textarea will be focused by the
        // existing effect that watches `myLocks` and `focusedLineId`.
        return;
      }

      // All other shortcuts require Ctrl/Cmd
      if (!e.ctrlKey && !e.metaKey) return;

      // Get the currently focused line (or fallback to expanded line)
      const currentLineId = focusedLineId !== null ? focusedLineId : expandedLineId;
      const currentLine = file.lines.find(line => line.id === currentLineId);
      
      // Ctrl+Alt+T: focus/Create Tag input in TagPanel (head users)
      if ((e.ctrlKey || e.metaKey) && e.altKey && e.key.toUpperCase() === 'T') {
        e.preventDefault();
        // Find the tag-create input
        const input = document.getElementById('tag-create-input');
        if (!input) return;
        // If there's a value, submit it
        const val = input.value ? input.value.trim() : '';
        if (val) {
          wsService.createTag(val);
          input.value = '';
        } else {
          try {
            input.focus();
            input.select();
          } catch (err) {}
        }
        return;
      }

      switch (key) {
        case 'E': // Ctrl+E: Expand/toggle current focused line
          e.preventDefault();
          if (currentLineId !== null) {
            setExpandedLineId((prev) => prev === currentLineId ? null : currentLineId);
          } else if (file.lines.length > 0) {
            const firstLine = file.lines[0];
            setFocusedLineId(firstLine.id);
            setExpandedLineId(firstLine.id);
          }
          break;
          
        case 'L': // Ctrl+L: Lock line
          e.preventDefault();
          if (currentLine && currentLine.lock === null) {
            wsService.lockLine(currentLine.id);
            setFocusedLineId(currentLine.id);
            setExpandedLineId(currentLine.id);
          }
          break;
          
        case 'A': // Ctrl+A: Add line
          e.preventDefault();
          if (currentLine) {
            wsService.addLine(currentLine.id);
            setFocusedLineId(currentLine.id);
            setExpandedLineId(currentLine.id);
          }
          break;
          
        case 'R': // Ctrl+R: Remove line
          e.preventDefault();
          if (currentLine && currentLine.lock === null) {
            wsService.removeLine(currentLine.id);
            setFocusedLineId(null);
            setExpandedLineId(null);
          }
          break;
          
        case 'I': // Ctrl+I: Invite button (show users)
          e.preventDefault();
          console.log('Invite shortcut (Ctrl+I) - Show invite/user list');
          break;
          
        case 'Q': // Ctrl+Q: Queue button
          e.preventDefault();
          if (currentLine && currentLine.lock !== null && currentLine.lock.userId !== userId) {
            wsService.lockLine(currentLine.id); // Join queue
            setFocusedLineId(currentLine.id);
            setExpandedLineId(currentLine.id);
          }
          break;
          
        case 'U': // Ctrl+U: Unlock line
          e.preventDefault();
          if (currentLine && currentLine.lock !== null && myLocks.has(currentLine.id)) {
            wsService.unlockLine(currentLine.id);
            setFocusedLineId(currentLine.id);
            setExpandedLineId(null); // Collapse after unlocking
          }
          break;
          
        default:
          break;
      }
    };

    // Handle Shift+S for save (no Ctrl required)
    const handleShiftS = (e) => {
      // Only trigger for Shift+S without Ctrl/Cmd so it matches user request
      if (e.shiftKey && !e.ctrlKey && !e.metaKey && e.key.toUpperCase() === 'S') {
        e.preventDefault();
        if (!file || !file.lines || file.lines.length === 0) return;

        const currentLineId = focusedLineId !== null ? focusedLineId : expandedLineId;
        const currentLine = file.lines.find(line => line.id === currentLineId);

        if (currentLine && myLocks.has(currentLine.id)) {
          // Find the textarea and get its content
          const textarea = document.querySelector(`[data-line-id="${currentLine.id}"] .line-textarea`);
          if (textarea && textarea.value) {
            wsService.updateLine(currentLine.id, textarea.value, currentLine.version);
          }
        }
      }
    };

    const globalKeyHandler = (e) => {
      handleKeyDown(e);
      handleShiftS(e);
    };
    
    window.addEventListener('keydown', globalKeyHandler);
    return () => window.removeEventListener('keydown', globalKeyHandler);
  }, [file, focusedLineId, expandedLineId, userId, myLocks]);

  // When we gain the lock for the currently focused line, put the cursor into
  // that line's textarea and ensure it's scrolled into view. This makes
  // Ctrl+L (or clicking Lock) immediately place focus for typing.
  useEffect(() => {
    if (focusedLineId === null) return;
    if (!myLocks || !myLocks.has(focusedLineId)) return;

    // Focus the textarea and move cursor to end
    setTimeout(() => {
      const textarea = linesContainerRef.current?.querySelector(
        `[data-line-id="${focusedLineId}"] .line-textarea`
      );
      if (textarea) {
        try {
          textarea.focus();
          // Move cursor to end
          const len = textarea.value ? textarea.value.length : 0;
          textarea.setSelectionRange(len, len);
        } catch (err) {
          // ignore focus errors
        }

        // Smooth scroll into view (centered)
        const lineElement = linesContainerRef.current?.querySelector(`[data-line-id="${focusedLineId}"]`);
        if (lineElement) {
          lineElement.scrollIntoView({ behavior: 'smooth', block: 'center' });
        }
      }
    }, 50);
  }, [focusedLineId, myLocks]);

  if (!file && connectionStatus === 'connected')
    return <div className="loading">Loading file…</div>;
  if (connectionStatus === 'disconnected' && !file)
    return <div className="loading">Connecting…</div>;

  return (
    <div className="editor-shell">
      <LockNotification 
        notification={lockNotification}
        onDismiss={dismissNotification}
        onGoToLine={handleGoToLockedLine}
      />
      <KeyboardShortcuts />
      <StatusBar status={connectionStatus} error={error} filename={file?.name} />

      <div className="editor-body">
        {/* ── Main editor pane ── */}
        <div className="editor-main">
          {/* Prepend line button — always visible at the top */}
          {myPerms.canWrite && (
            <button
              className="btn-prepend-line"
              onClick={handlePrependLine}
              title="Insert new line at the top"
            >
              + Add line at top
            </button>
          )}

          <div className="lines-container" ref={linesContainerRef}>
            {(file?.lines || []).map((line) => {
              const queue = lineQueues.get(line.id) || [];
              const queueLength = queue.length;
              const myPos = myQueuePos.get(line.id);
              const isExpanded = expandedLineId === line.id;

              return (
                <div key={line.id} data-line-id={line.id}>
                  <LineEditor
                  line={line}
                  isMine={myLocks.has(line.id)}
                  canForceUnlock={myPerms.canForceUnlock}
                  pendingRenewal={pendingRenewals.has(line.id)}
                  onConfirmRenewal={confirmRenewal}
                  onDenyRenewal={denyRenewal}
                  myQueuePosition={myPos}
                  queueLength={queueLength}
                  isExpanded={isExpanded}
                  onToggleExpand={handleToggleLineExpand}
                  />
                </div>
              );
            })}
          </div>
        </div>

        {/* ── Sidebar ── */}
        <aside className="sidebar">
          <UserPresence activeUsers={activeUsers} file={file} myUserId={userId} />
          <TagPanel file={file} myUserId={userId} />
        </aside>
      </div>
    </div>
  );
}

// ── Root ──────────────────────────────────────────────────────────────────────

export default function App() {
  const [session, setSession] = useState(null);
  const handleJoin = useCallback((fileId, userId, username) => {
    setSession({ fileId, userId, username });
  }, []);

  if (!session) return <LoginScreen onJoin={handleJoin} />;
  return <Editor fileId={session.fileId} userId={session.userId} username={session.username} />;
}