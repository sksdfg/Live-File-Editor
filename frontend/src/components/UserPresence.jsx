// src/components/UserPresence.jsx
//
// Shows currently connected users and allows the head user to invite/remove.

import React, { useState, useCallback } from 'react';
import { wsService } from '../services/websocket.js';

export function UserPresence({ activeUsers, file, myUserId }) {
  const [inviteUsername, setInviteUsername] = useState('');
  const [inviteRole, setInviteRole] = useState('writer');
  const [showInvite, setShowInvite] = useState(false);

  const isHead = file && file.headUserId === myUserId;
  const myPerms = file?.permissions?.[myUserId] || {};

  const handleInvite = useCallback(() => {
    if (!inviteUsername.trim()) return;
    wsService.inviteUser(inviteUsername.trim(), inviteRole);
    setInviteUsername('');
    setShowInvite(false);
  }, [inviteUsername, inviteRole]);

  const handleRemove = useCallback((targetId) => {
    if (!confirm(`Remove user ${targetId}?`)) return;
    wsService.removeUser(targetId);
  }, []);

  return (
    <div className="panel presence-panel">
      <h3 className="panel-title">
        <span className="dot dot-green" />
        Active Users ({activeUsers.length})
      </h3>

      <ul className="user-list">
        {activeUsers.map((u) => (
          <li key={u.id} className="user-item">
            <span className="user-avatar">{u.username[0].toUpperCase()}</span>
            <span className="user-name">{u.username}</span>
            {file?.headUserId === u.id && <span className="role-badge head">owner</span>}
            {myPerms.canInvite && u.id !== myUserId && u.id !== file?.headUserId && (
              <button
                className="btn btn-remove"
                onClick={() => handleRemove(u.id)}
                title="Remove user"
              >
                ✕
              </button>
            )}
          </li>
        ))}
      </ul>

      {myPerms.canInvite && (
        <div className="invite-section">
          {!showInvite ? (
            <button className="btn btn-invite" onClick={() => setShowInvite(true)}>
              + Invite
            </button>
          ) : (
            <div className="invite-form">
              <input
                className="input"
                value={inviteUsername}
                onChange={(e) => setInviteUsername(e.target.value)}
                placeholder="username"
                onKeyDown={(e) => e.key === 'Enter' && handleInvite()}
              />
              <select
                className="select"
                value={inviteRole}
                onChange={(e) => setInviteRole(e.target.value)}
              >
                <option value="writer">writer</option>
                <option value="reader">reader</option>
              </select>
              <button className="btn btn-lock" onClick={handleInvite}>Send</button>
              <button className="btn btn-unlock" onClick={() => setShowInvite(false)}>Cancel</button>
            </div>
          )}
        </div>
      )}
    </div>
  );
}
