"use client";

import { useEffect, useState } from "react";
import { shareTargets } from "@/lib/post-page";

const FONT_SIZES = [15, 16.5, 18, 20];
const FONT_KEY = "vabobd-post-font-size";

/** Reading progress bar fixed to the top of the viewport. */
export function ReadingProgress() {
  const [progress, setProgress] = useState(0);
  useEffect(() => {
    const onScroll = () => {
      const el = document.documentElement;
      const max = el.scrollHeight - el.clientHeight;
      setProgress(max > 0 ? Math.min(1, el.scrollTop / max) : 0);
    };
    onScroll();
    window.addEventListener("scroll", onScroll, { passive: true });
    return () => window.removeEventListener("scroll", onScroll);
  }, []);
  return (
    <div className="reading-progress" aria-hidden="true">
      <div style={{ width: `${progress * 100}%` }} />
    </div>
  );
}

/** Share buttons + copy link. Share intents opt out of the external guard. */
export function ShareRow({ url, title }: { url: string; title: string }) {
  const [copied, setCopied] = useState(false);
  return (
    <div className="share-row post-share" aria-label="পোস্টটি share করুন">
      <span className="post-share-label">Share করুন:</span>
      {shareTargets(url, title).map((t) => (
        <a
          key={t.id}
          href={t.href}
          target="_blank"
          rel="noopener noreferrer"
          data-no-external-guard=""
          className="tag-chip"
        >
          {t.label}
        </a>
      ))}
      <button
        type="button"
        className="tag-chip post-share-copy"
        onClick={async () => {
          try {
            await navigator.clipboard.writeText(url);
            setCopied(true);
            setTimeout(() => setCopied(false), 2000);
          } catch {
            setCopied(false);
          }
        }}
      >
        {copied ? "Link copy হয়েছে ✓" : "Link copy করুন"}
      </button>
    </div>
  );
}

/** Reader font-size control; remembered across posts. */
export function FontSizeControl() {
  const [index, setIndex] = useState(() => {
    if (typeof window === "undefined") return 1;
    const saved = Number(localStorage.getItem(FONT_KEY));
    return Number.isInteger(saved) && saved >= 0 && saved < FONT_SIZES.length ? saved : 1;
  });
  useEffect(() => {
    const body = document.querySelector<HTMLElement>(".body-text");
    if (body) body.style.fontSize = `${FONT_SIZES[index]}px`;
    localStorage.setItem(FONT_KEY, String(index));
  }, [index]);
  return (
    <span className="font-size-control" aria-label="লেখার আকার">
      <button
        type="button"
        aria-label="লেখা ছোট করুন"
        disabled={index === 0}
        onClick={() => setIndex((i) => Math.max(0, i - 1))}
      >
        অ−
      </button>
      <button
        type="button"
        aria-label="লেখা বড় করুন"
        disabled={index === FONT_SIZES.length - 1}
        onClick={() => setIndex((i) => Math.min(FONT_SIZES.length - 1, i + 1))}
      >
        অ+
      </button>
    </span>
  );
}

/** Back-to-top button, appears after scrolling. */
export function BackToTop() {
  const [visible, setVisible] = useState(false);
  useEffect(() => {
    const onScroll = () => setVisible(window.scrollY > 700);
    onScroll();
    window.addEventListener("scroll", onScroll, { passive: true });
    return () => window.removeEventListener("scroll", onScroll);
  }, []);
  if (!visible) return null;
  return (
    <button
      type="button"
      className="back-to-top"
      aria-label="উপরে যান"
      onClick={() => window.scrollTo({ top: 0, behavior: "smooth" })}
    >
      ↑
    </button>
  );
}
