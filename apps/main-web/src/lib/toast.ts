// Toast feedback for actions whose result is not obvious from the page
// itself (publish, follow, bookmark, report, save). Any client component
// calls toast("…"); the single ToastHost in the root layout renders it.
// The queue logic is pure and unit-tested.

export const TOAST_EVENT = "vabobd:toast";
export const MAX_TOASTS = 3;

export interface ToastItem {
  id: number;
  message: string;
}

/** Append a toast, dropping the oldest beyond the cap and ignoring an
 *  exact duplicate of the newest (double-tap protection). */
export function pushToast(queue: ToastItem[], item: ToastItem): ToastItem[] {
  if (queue[queue.length - 1]?.message === item.message) return queue;
  return [...queue, item].slice(-MAX_TOASTS);
}

export function dismissToast(queue: ToastItem[], id: number): ToastItem[] {
  return queue.filter((t) => t.id !== id);
}

let nextId = 1;

export function toast(message: string): void {
  if (typeof window === "undefined") return;
  window.dispatchEvent(
    new CustomEvent<ToastItem>(TOAST_EVENT, {
      detail: { id: nextId++, message },
    }),
  );
}
