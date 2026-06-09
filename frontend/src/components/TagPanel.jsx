// src/components/TagPanel.jsx
//
// TagPanel shows existing immutable file snapshots (tags) and
// allows the head user to create new ones.
//
// Tags are read-only by design — you can browse their content
// but cannot edit them. This mirrors git tags semantics.

import React, { useState, useCallback } from 'react';
import { wsService } from '../services/websocket.js';

export function TagPanel({ file, myUserId }) {
  const [tagName, setTagName] = useState('');
  const [viewingTag, setViewingTag] = useState(null); // FileTag | null

  const isHead = file && file.headUserId === myUserId;
  const tags = file?.tags || [];

  const handleCreate = useCallback(() => {
    if (!tagName.trim()) return;
    wsService.createTag(tagName.trim());
    setTagName('');
  }, [tagName]);

  return (
    <div className="panel tag-panel">
      <h3 className="panel-title">🏷 Snapshots ({tags.length})</h3>

      {isHead && (
        <div className="tag-create">
          <input
            id="tag-create-input"
            className="input"
            value={tagName}
            onChange={(e) => setTagName(e.target.value)}
            placeholder="v1.0, milestone-1 ..."
            onKeyDown={(e) => e.key === 'Enter' && handleCreate()}
          />
          <button className="btn btn-lock" onClick={handleCreate}>
            Create Tag
          </button>
        </div>
      )}

      {tags.length === 0 && (
        <p className="empty-state">No snapshots yet.</p>
      )}

      <ul className="tag-list">
        {tags.map((tag) => (
          <li key={tag.name} className="tag-item">
            <div className="tag-header">
              <span className="tag-name">{tag.name}</span>
              <span className="tag-meta">
                {new Date(tag.createdAt).toLocaleString()}
              </span>
              <button
                className="btn btn-view"
                onClick={() => setViewingTag(viewingTag?.name === tag.name ? null : tag)}
              >
                {viewingTag?.name === tag.name ? 'Hide' : 'View'}
              </button>
              {isHead && (
                <button
                  className="btn btn-write"
                  onClick={() => wsService.writeTagToFile(tag.name)}
                  title="Write tag content to disk"
                >
                  Save
                </button>
              )}
            </div>

            {viewingTag?.name === tag.name && (
              <div className="tag-snapshot">
                <div className="snapshot-header">
                  Snapshot: <strong>{tag.name}</strong>
                  <span className="snapshot-immutable">immutable</span>
                </div>
                {tag.lines.map((sl) => (
                  <div key={sl.id} className="snapshot-line">
                    <span className="line-number">{sl.id + 1}</span>
                    <span className="snapshot-content">{sl.content}</span>
                    <span className="line-version">v{sl.version}</span>
                  </div>
                ))}
              </div>
            )}
          </li>
        ))}
      </ul>
    </div>
  );
}
