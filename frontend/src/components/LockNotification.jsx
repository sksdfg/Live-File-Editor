import React, { useEffect, useState } from 'react';

export function LockNotification({ notification, onDismiss, onGoToLine }) {
  const [isVisible, setIsVisible] = useState(false);

  useEffect(() => {
    if (notification) {
      setIsVisible(true);
      // Auto-dismiss after 8 seconds
      const timer = setTimeout(() => {
        setIsVisible(false);
        setTimeout(onDismiss, 300); // Wait for fade-out animation
      }, 8000);
      return () => clearTimeout(timer);
    }
  }, [notification, onDismiss]);

  if (!notification) return null;

  const handleGoToLine = () => {
    onGoToLine(notification.lineId);
    setIsVisible(false);
  };

  return (
    <div className={`lock-notification ${isVisible ? 'visible' : 'hidden'}`}>
      <div className="lock-notification-content">
        <div className="lock-notification-icon">🔓</div>
        <div className="lock-notification-text">
          <div className="lock-notification-title">Your Lock is Ready!</div>
          <div className="lock-notification-message">
            You've been granted the lock on line {notification.lineId + 1}
          </div>
        </div>
        <div className="lock-notification-actions">
          <button
            className="btn lock-notification-btn-go"
            onClick={handleGoToLine}
            title="Go to the locked line"
          >
            Go to Line
          </button>
          <button
            className="btn lock-notification-btn-dismiss"
            onClick={() => setIsVisible(false)}
            title="Dismiss notification"
          >
            ✕
          </button>
        </div>
      </div>
    </div>
  );
}
