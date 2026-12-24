"use client";

// Single toast host mounted in the root layout. Toasts auto-dismiss,
// can be closed manually, and are announced via aria-live. Entrance
// animation is CSS and stops under prefers-reduced-motion.

import { useEffect, useState } from "react";
import {
  TOAST_EVENT,
  dismissToast,
  pushToast,
  type ToastItem,
} from "@/lib/toast";

const AUTO_DISMISS_MS = 3600;

export function ToastHost() {
  const [queue, setQueue] = useState<ToastItem[]>([]);

  useEffect(() => {
    const onToast = (e: Event) => {
      const item = (e as CustomEvent<ToastItem>).detail;
      if (!item?.message) return;
      setQueue((q) => pushToast(q, item));
      window.setTimeout(
        () => setQueue((q) => dismissToast(q, item.id)),
        AUTO_DISMISS_MS,
      );
    };
    window.addEventListener(TOAST_EVENT, onToast);
    return () => window.removeEventListener(TOAST_EVENT, onToast);
  }, []);

  if (queue.length === 0) return null;
  return (
    <div className="toast-host" aria-live="polite">
      {queue.map((t) => (
        <div key={t.id} className="toast" role="status">
          <span>{t.message}</span>
          <button
            type="button"
            className="toast-close"
            aria-label="বন্ধ করুন"
            onClick={() => setQueue((q) => dismissToast(q, t.id))}
          >
            ✕
          </button>
        </div>
      ))}
    </div>
  );
}
