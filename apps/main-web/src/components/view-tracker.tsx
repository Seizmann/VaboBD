"use client";

// ViewTracker (roadmap step 13, REQUIREMENT §9.3): reports public and
// earning views for a post page.
//  - Light ping on load (active_seconds 0): counts the public view.
//  - Active time accumulates only while the document is visible;
//    background-tab time never counts.
//  - Scroll flag after a meaningful scroll (300px or 25% of the page).
//  - One valid ping once active >= 30s and scrolled; also sent on
//    pagehide if the threshold was met but the interval had not fired.
//  - Guests get a localStorage anonymous id (dedupe signal; the server
//    stores only an HMAC hash of it with IP/UA, never the raw values).
//  - Do Not Track: respected by skipping the earning ping and the
//    anonymous id; the light public-count ping still fires without an
//    id (server dedupes by hashed IP/UA only). Documented in
//    docs/wallet.md.

import { useEffect } from "react";
import { API_BASE } from "@/lib/api";

const VALID_SECONDS = 30;
const ANON_KEY = "vabobd_anon_id";

function anonymousId(): string | undefined {
  try {
    let id = window.localStorage.getItem(ANON_KEY);
    if (!id) {
      id =
        typeof crypto !== "undefined" && "randomUUID" in crypto
          ? crypto.randomUUID()
          : `anon-${Date.now()}-${Math.random().toString(36).slice(2)}`;
      window.localStorage.setItem(ANON_KEY, id);
    }
    return id;
  } catch {
    return undefined;
  }
}

function doNotTrack(): boolean {
  return (
    navigator.doNotTrack === "1" ||
    (window as unknown as { doNotTrack?: string }).doNotTrack === "1"
  );
}

export function ViewTracker({ slug }: { slug: string }) {
  useEffect(() => {
    const dnt = doNotTrack();
    const anon = dnt ? undefined : anonymousId();
    let activeSeconds = 0;
    let scrolled = false;
    let validSent = false;
    let lastTick = Date.now();

    const send = (seconds: number, didScroll: boolean) => {
      const body: Record<string, unknown> = {
        active_seconds: Math.floor(seconds),
        scrolled: didScroll,
      };
      if (anon) body.anonymous_id = anon;
      fetch(`${API_BASE}/api/v1/posts/${encodeURIComponent(slug)}/view`, {
        method: "POST",
        credentials: "include",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body),
        keepalive: true,
      }).catch(() => {});
    };

    // Light public-count ping.
    send(0, false);
    if (dnt) return;

    const maybeSendValid = () => {
      if (!validSent && scrolled && activeSeconds >= VALID_SECONDS) {
        validSent = true;
        send(activeSeconds, true);
      }
    };

    const tick = () => {
      const now = Date.now();
      if (document.visibilityState === "visible") {
        activeSeconds += (now - lastTick) / 1000;
      }
      lastTick = now;
      maybeSendValid();
    };
    const interval = window.setInterval(tick, 1000);

    const onScroll = () => {
      if (scrolled) return;
      const doc = document.documentElement;
      const scrollable = doc.scrollHeight - window.innerHeight;
      const y = window.scrollY;
      if (y >= 300 || (scrollable > 0 && y / scrollable >= 0.25)) {
        scrolled = true;
        maybeSendValid();
      }
    };
    const onVisibility = () => {
      tick();
    };
    const onPageHide = () => {
      tick();
      maybeSendValid();
    };

    window.addEventListener("scroll", onScroll, { passive: true });
    document.addEventListener("visibilitychange", onVisibility);
    window.addEventListener("pagehide", onPageHide);
    onScroll();

    return () => {
      window.clearInterval(interval);
      window.removeEventListener("scroll", onScroll);
      document.removeEventListener("visibilitychange", onVisibility);
      window.removeEventListener("pagehide", onPageHide);
    };
  }, [slug]);

  return null;
}
