"use client";

import { useEffect, useState } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { apiPost, apiRequest, fetchMe, type Me } from "@/lib/api";
import { Avatar } from "./avatar";

export function HeaderAuth() {
  const router = useRouter();
  const [me, setMe] = useState<Me | null | undefined>(undefined);
  const [unread, setUnread] = useState(0);

  useEffect(() => {
    let alive = true;
    fetchMe().then((m) => {
      if (!alive) return;
      setMe(m);
      if (m) {
        apiRequest<{ unread_count: number }>(
          "GET",
          "/api/v1/me/notifications/unread-count",
        )
          .then((d) => alive && setUnread(d.unread_count))
          .catch(() => {});
      }
    });
    return () => {
      alive = false;
    };
  }, []);

  if (me === undefined) return <div className="header-auth" aria-hidden="true" />;
  if (!me) {
    return (
      <div className="header-auth">
        <Link href="/login" className="auth-login">
          Login
        </Link>
        <Link href="/register" className="auth-signup">
          Signup
        </Link>
      </div>
    );
  }
  return (
    <div className="header-auth">
      <Link href="/notifications" className="auth-login bell" aria-label="Notification">
        🔔
        {unread > 0 ? <span className="bell-badge">{unread > 99 ? "৯৯+" : unread}</span> : null}
      </Link>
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
      </Link>
      <button
        type="button"
        className="auth-signup"
        style={{ border: "none" }}
        onClick={async () => {
          await apiPost("/api/v1/auth/logout", {}).catch(() => null);
          setMe(null);
          router.push("/");
          router.refresh();
        }}
      >
        Logout
      </button>
    </div>
  );
}
