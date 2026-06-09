import React, { useState, useEffect } from 'react';

export function KeyboardShortcuts() {
  const [showHelp, setShowHelp] = useState(false);

  // Add global keyboard listener for ? key to toggle help
  useEffect(() => {
    const handleKeyDown = (e) => {
      if (e.key === '?' || (e.shiftKey && e.key === '/')) {
        e.preventDefault();
        setShowHelp((prev) => !prev);
      }
      if (e.key === 'Escape' && showHelp) {
        e.preventDefault();
        setShowHelp(false);
      }
    };

    window.addEventListener('keydown', handleKeyDown);
    return () => window.removeEventListener('keydown', handleKeyDown);
  }, [showHelp]);

  const shortcuts = [
    { key: '↑ / ↓ Arrow', action: 'Navigate', description: 'Move between lines (no mouse needed)' },
    { key: 'Ctrl + E', action: 'Expand', description: 'Toggle action buttons on focused line' },
  { key: 'Ctrl + Alt + T', action: 'Create Tag', description: 'Focus/Create tag input (head users)' },
    { key: 'Ctrl + L', action: 'Lock Line', description: 'Lock the focused line for editing' },
    { key: 'Ctrl + A', action: 'Add Line', description: 'Insert a new line after focused line' },
    { key: 'Ctrl + R', action: 'Remove Line', description: 'Delete the focused line' },
    { key: 'Ctrl + I', action: 'Invite', description: 'Show user presence / invite panel' },
    { key: 'Ctrl + Q', action: 'Queue', description: 'Join the queue for a locked line' },
    { key: 'Ctrl + U', action: 'Unlock', description: 'Save changes and release the lock' },
  { key: 'Shift + S', action: 'Save', description: 'Save changes to current/focused line' },
  { key: 'Enter', action: 'Keep Lock', description: 'Keep lock on line when prompted after 15 seconds' },
  { key: 'Esc', action: 'Release Lock', description: 'Release lock on line when prompted after 15 seconds' },
  { key: 'F2', action: 'Focus / Edit', description: 'Focus, expand and lock the current line for editing' },
    { key: 'Esc', action: 'Cancel', description: 'Cancel editing and release lock' },
    { key: '? or Shift+/', action: 'Help', description: 'Show this keyboard shortcuts menu' },
  ];

  return (
    <>
      <button
        className="btn-keyboard-help"
        onClick={() => setShowHelp(!showHelp)}
        title="Show keyboard shortcuts (? key)"
      >
        ⌨️
      </button>

      {showHelp && (
        <div className="keyboard-shortcuts-modal" onClick={() => setShowHelp(false)}>
          <div className="keyboard-shortcuts-content" onClick={(e) => e.stopPropagation()}>
            <div className="keyboard-shortcuts-header">
              <h2>⌨️ Keyboard Shortcuts</h2>
              <button
                className="btn-close-modal"
                onClick={() => setShowHelp(false)}
                title="Close (Esc)"
              >
                ✕
              </button>
            </div>

            <div className="keyboard-shortcuts-list">
              {shortcuts.map((shortcut, index) => (
                <div key={index} className="shortcut-item">
                  <div className="shortcut-key">{shortcut.key}</div>
                  <div className="shortcut-info">
                    <div className="shortcut-action">{shortcut.action}</div>
                    <div className="shortcut-description">{shortcut.description}</div>
                  </div>
                </div>
              ))}
            </div>

            <div className="keyboard-shortcuts-footer">
              <p>💡 Tip: Hover over buttons to see their keyboard shortcuts</p>
            </div>
          </div>
        </div>
      )}
    </>
  );
}
