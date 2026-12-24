"use client";

// Profile-page action slot: Edit Profile on your own profile, Follow on
// everyone else's (owner decision 2026-12-24). The profile page itself is
// server-rendered without the session, so ownership is a client check.

import { useEffect, useState } from "react";
import Link from "next/link";
import { fetchMe, type Me } from "@/lib/api";
import { FollowButton } from "./engagement";

export function ProfileActions({ username }: { username: string }) {
  const [me, setMe] = useState<Me | null | undefined>(undefined);

  useEffect(() => {
    let alive = true;
    fetchMe().then((who) => alive && setMe(who));
    return () => {
      alive = false;
    };
  }, []);

  // Wait for the session check so your own profile never flashes Follow.
  if (me === undefined) return null;
  if (me && me.username.toLowerCase() === username.toLowerCase()) {
    return (
      <Link href="/settings/profile" className="like-btn">
        Edit Profile
      </Link>
    );
  }
  return <FollowButton username={username} />;
}
