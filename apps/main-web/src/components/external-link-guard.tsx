"use client";

import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { externalHost, isExternalUrl } from "@/lib/post-page";

/**
 * Leaving-site popup for external links inside a post. Clicking a link
 * to another site first shows where the reader is going; only the
 * explicit continue button opens it (new tab, noopener). Same-site,
 * anchor, mailto/tel and modifier-clicks are untouched. Links that opt
 * out with data-no-external-guard (share intents) pass through.
 */
export function ExternalLinkGuard({ children }: { children: ReactNode }) {
  const [pending, setPending] = useState<string | null>(null);
  const continueRef = useRef<HTMLButtonElement>(null);

  const onClick = useCallback((e: React.MouseEvent) => {
    if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) {
      return;
    }
    const anchor = (e.target as HTMLElement).closest?.("a[href]") as HTMLAnchorElement | null;
    if (!anchor || anchor.dataset.noExternalGuard !== undefined) return;
    const href = anchor.getAttribute("href") ?? "";
    if (!isExternalUrl(href, window.location.hostname)) return;
    e.preventDefault();
    setPending(anchor.href);
  }, []);

  useEffect(() => {
    if (!pending) return;
    continueRef.current?.focus();
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setPending(null);
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [pending]);

  return (
    <div onClick={onClick}>
      {children}
      {pending ? (
        <div
          className="ext-guard-backdrop"
          role="presentation"
          onClick={() => setPending(null)}
        >
          <div
            className="ext-guard"
            role="alertdialog"
            aria-modal="true"
            aria-labelledby="ext-guard-title"
            aria-describedby="ext-guard-desc"
            onClick={(e) => e.stopPropagation()}
          >
            <h2 id="ext-guard-title">আপনি VaboBD ছেড়ে যাচ্ছেন</h2>
            <p id="ext-guard-desc">
              এই link-টি অন্য একটি site-এ নিয়ে যাবে:{" "}
              <strong>{externalHost(pending)}</strong>
              <span className="ext-guard-url">{pending}</span>
              বাইরের site-এর content-এর জন্য VaboBD দায়ী নয়। যাওয়ার আগে
              ঠিকানাটি যাচাই করে নিন।
            </p>
            <div className="ext-guard-actions">
              <button type="button" className="ext-guard-cancel" onClick={() => setPending(null)}>
                এখানেই থাকুন
              </button>
              <button
                type="button"
                ref={continueRef}
                className="ext-guard-continue"
                onClick={() => {
                  window.open(pending, "_blank", "noopener,noreferrer");
                  setPending(null);
                }}
              >
                {externalHost(pending)}-এ যান
              </button>
            </div>
          </div>
        </div>
      ) : null}
    </div>
  );
}
