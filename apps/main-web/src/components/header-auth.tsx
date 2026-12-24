"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { apiPost, apiRequest, fetchMe, type Me } from "@/lib/api";
import { Avatar } from "./avatar";
import { VerifiedBadge } from "./verified-badge";
import {
  UNREAD_EVENT,
  UNREAD_POLL_MS,
  shouldPollUnread,
  type UnreadDetail,
} from "@/lib/sync";

const NAV_LINKS = [
  { href: "/", label: "হোম" },
  { href: "/categories", label: "ক্যাটাগরি" },
  { href: "/search", label: "খুঁজুন" },
  { href: "/write", label: "লিখুন" },
] as const;

function Bell({ unread, onClick }: { unread: number; onClick?: () => void }) {
  return (
    <Link
      href="/notifications"
      className="auth-login bell"
      aria-label="Notification"
      onClick={onClick}
    >
      <svg
        className="bell-icon"
        width="20"
        height="20"
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        strokeWidth="2"
        strokeLinecap="round"
        strokeLinejoin="round"
        aria-hidden="true"
      >
        <path d="M6 8a6 6 0 0 1 12 0c0 7 3 9 3 9H3s3-2 3-9" />
        <path d="M10.3 21a1.94 1.94 0 0 0 3.4 0" />
      </svg>
      {unread > 0 ? (
        <span className="bell-badge">{unread > 99 ? "৯৯+" : unread}</span>
      ) : null}
    </Link>
  );
}

/**
 * Mobile header controls (bell + hamburger + menu panel), shown by CSS
 * only below the header breakpoint; the desktop row and pill nav are
 * hidden there instead. Presentational so it can be render-tested
 * without a DOM; HeaderAuth owns session/open state and logout.
 */
export function MobileMenu({
  me,
  unread,
  open,
  onToggle,
  onClose,
  onLogout,
}: {
  me: Me | null | undefined;
  unread: number;
  open: boolean;
  onToggle: () => void;
  onClose: () => void;
  onLogout: () => void;
}) {
  const buttonRef = useRef<HTMLButtonElement>(null);
  const firstLinkRef = useRef<HTMLAnchorElement>(null);
  const wasOpen = useRef(false);

  // Focus the first menu link on open; hand focus back to the hamburger
  // when the menu closes while focus is still inside it (e.g. Escape).
  useEffect(() => {
    if (open) {
      firstLinkRef.current?.focus();
    } else if (wasOpen.current) {
      const panel = document.getElementById("mobile-menu");
      if (panel?.contains(document.activeElement)) buttonRef.current?.focus();
    }
    wasOpen.current = open;
  }, [open ]);

  return (
    <div className="header-mobile">
      {me ? <Bell unread={unread} onClick={onClose} /> : null}
      <button
        ref={buttonRef}
        type="button"
        className="menu-button"
        aria-expanded={open}
        aria-controls="mobile-menu"
        aria-label={open ? "মেনু বন্ধ করুন" : "মেনু খুলুন"}
        onClick={onToggle}
      >
        <span className="menu-button-bar" aria-hidden="true" />
        <span className="menu-button-bar" aria-hidden="true" />
        <span className="menu-button-bar" aria-hidden="true" />
      </button>
      <nav
        id="mobile-menu"
        className="mobile-menu"
        aria-label="মোবাইল মেনু"
        hidden={!open}
      >
        {NAV_LINKS.map((link, i) => (
          <Link
            key={link.href}
            ref={i === 0 ? firstLinkRef : undefined}
            href={link.href}
            className={`mobile-menu-link${link.href === "/write" ? " mobile-menu-write" : ""}`}
            onClick={onClose}
          >
            {link.label}
          </Link>
        ))}
        {me === undefined ? null : me ? (
          <>
            <hr className="mobile-menu-divider" />
            <Link href="/bookmarks" className="mobile-menu-link" onClick={onClose}>
              সংরক্ষিত
            </Link>
            <Link href="/my-posts" className="mobile-menu-link" onClick={onClose}>
              আমার পোস্ট
            </Link>
            <Link href="/wallet" className="mobile-menu-link" onClick={onClose}>
              ভাবনা
            </Link>
            <Link
              href={`/@${me.username}`}
              className="mobile-menu-link mobile-menu-profile"
              onClick={onClose}
            >
              <Avatar
                name={me.display_name}
                size={30}
                src={me.avatar_url}
                mediaId={me.avatar_media_id}
                username={me.username}
              />
              {me.display_name}
              <VerifiedBadge verified={me.is_verified} size={15} />
            </Link>
            <button
              type="button"
              className="mobile-menu-link mobile-menu-logout"
              onClick={onLogout}
            >
              Logout
            </button>
          </>
        ) : (
          <>
            <hr className="mobile-menu-divider" />
            <Link href="/login" className="mobile-menu-link" onClick={onClose}>
              Login
            </Link>
            <Link
              href="/register"
              className="mobile-menu-link mobile-menu-write"
              onClick={onClose}
            >
              Signup
            </Link>
          </>
        )}
      </nav>
    </div>
  );
}

export function HeaderAuth() {
  const router = useRouter();
  const pathname = usePathname();
  const [me, setMe] = useState<Me | null | undefined>(undefined);
  const [unread, setUnread] = useState(0);
  const [menuOpen, setMenuOpen] = useState(false);
  const [loggingOut, setLoggingOut] = useState(false);
  const rootRef = useRef<HTMLDivElement>(null);

  const refreshUnread = useCallback(() => {
    apiRequest<{ unread_count: number }>(
      "GET",
      "/api/v1/me/notifications/unread-count",
    )
      .then((d) => setUnread(d.unread_count))
      .catch(() => {});
  }, []);

  useEffect(() => {
    let alive = true;
    fetchMe().then((m) => {
      if (!alive) return;
      setMe(m);
      if (m) refreshUnread();
    });
    return () => {
      alive = false;
    };
  }, [refreshUnread]);

  // The bell used to fetch once on mount and go stale for the whole
  // session. Now: instant updates from the notifications list via
  // UNREAD_EVENT, a refetch on navigation and when the tab regains
  // focus, and a 30s poll while the tab is visible — so a comment,
  // like, or follow from someone else lights the bell without the
  // reader refreshing or navigating anywhere.
  useEffect(() => {
    const onUnread = (e: Event) => {
      const detail = (e as CustomEvent<UnreadDetail>).detail;
      if (!detail) return;
      setUnread((prev) =>
        detail.count !== undefined
          ? detail.count
          : Math.max(0, prev + (detail.delta ?? 0)),
      );
    };
    window.addEventListener(UNREAD_EVENT, onUnread);
    return () => window.removeEventListener(UNREAD_EVENT, onUnread);
  }, []);

  useEffect(() => {
    if (me) refreshUnread();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [pathname]);

  useEffect(() => {
    if (!me) return;
    const onFocus = () => refreshUnread();
    const onVisible = () => {
      if (document.visibilityState === "visible") refreshUnread();
    };
    window.addEventListener("focus", onFocus);
    document.addEventListener("visibilitychange", onVisible);
    const poll = window.setInterval(() => {
      if (shouldPollUnread(document.visibilityState)) refreshUnread();
    }, UNREAD_POLL_MS);
    return () => {
      window.removeEventListener("focus", onFocus);
      document.removeEventListener("visibilitychange", onVisible);
      window.clearInterval(poll);
    };
  }, [me, refreshUnread]);

  // Close the mobile menu on Escape or a pointer press outside the header
  // controls (link clicks close it via onClose in MobileMenu).
  useEffect(() => {
    if (!menuOpen) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") setMenuOpen(false);
    };
    const onPointerDown = (e: PointerEvent) => {
      if (!rootRef.current?.contains(e.target as Node)) setMenuOpen(false);
    };
    document.addEventListener("keydown", onKeyDown);
    document.addEventListener("pointerdown", onPointerDown);
    return () => {
      document.removeEventListener("keydown", onKeyDown);
      document.removeEventListener("pointerdown", onPointerDown);
    };
  }, [menuOpen]);

  const logout = async () => {
    if (loggingOut) return;
    setLoggingOut(true);
    setMenuOpen(false);
    await apiPost("/api/v1/auth/logout", {}).catch(() => null);
    setMe(null);
    setUnread(0);
    setLoggingOut(false);
    router.push("/");
    router.refresh();
  };

  return (
    <div ref={rootRef} className="header-controls">
      {me === undefined ? (
        <div className="header-auth header-desktop" aria-hidden="true">
          <span className="skl header-auth-skel" />
        </div>
      ) : !me ? (
        <div className="header-auth header-desktop">
          <Link href="/login" className="auth-login">
            Login
          </Link>
          <Link href="/register" className="auth-signup">
            Signup
          </Link>
        </div>
      ) : (
        <div className="header-auth header-desktop">
          <Bell unread={unread} />
          <Link href="/bookmarks" className="auth-login">
            সংরক্ষিত
          </Link>
          <Link href="/my-posts" className="auth-login">
            আমার পোস্ট
          </Link>
          <Link href="/wallet" className="auth-login">
            ভাবনা
          </Link>
          <Link href={`/@${me.username}`} className="auth-login auth-profile">
            <Avatar name={me.display_name} size={26} src={me.avatar_url} mediaId={me.avatar_media_id} username={me.username} />
            {me.display_name}
            <VerifiedBadge verified={me.is_verified} size={14} />
          </Link>
          <button
            type="button"
            className="auth-signup"
            style={{ border: "none" }}
            disabled={loggingOut}
            aria-busy={loggingOut}
            onClick={() => void logout()}
          >
            {loggingOut ? "অপেক্ষা করুন…" : "Logout"}
          </button>
        </div>
      )}
      <MobileMenu
        me={me}
        unread={unread}
        open={menuOpen}
        onToggle={() => setMenuOpen((v) => !v)}
        onClose={() => setMenuOpen(false)}
        onLogout={logout}
      />
    </div>
  );
}
