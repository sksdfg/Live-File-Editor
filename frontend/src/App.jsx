import React, { useState, useCallback, useMemo, useRef } from 'react';
import { useWebSocket } from './hooks/useWebSocket.js';
import { LineEditor } from './components/LineEditor.jsx';
import { UserPresence } from './components/UserPresence.jsx';
import { TagPanel } from './components/TagPanel.jsx';
import { LockNotification } from './components/LockNotification.jsx';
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