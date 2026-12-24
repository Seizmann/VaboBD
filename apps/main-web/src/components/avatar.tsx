"use client";

// Round avatar: image when one resolves (direct URL, media id, or public
// profile by username), initial letter otherwise / on image error.
import { useEffect, useState } from "react";
import { resolveAvatarUrl, safeImageUrl } from "@/lib/avatar";

const AVATAR_COLORS = ["#0a3d2c", "#b08d4c", "#7a4a2b", "#34558b", "#6b3a5b"];

export function Avatar({
  name,
  size = 40,
  src,
  mediaId,
  username,
}: {
  name: string;
  size?: number;
  src?: string | null;
  mediaId?: string | null;
  username?: string | null;
}) {
  const sourceKey = src ?? mediaId ?? username ?? "";
  const [resolved, setResolved] = useState<{ key: string; url: string | null } | null>(null);
  const [failedUrl, setFailedUrl] = useState<string | null>(null);

  useEffect(() => {
    if (src || (!mediaId && !username)) return;
    let alive = true;
    resolveAvatarUrl({ avatar_media_id: mediaId, username }).then((url) => {
      if (alive) setResolved({ key: sourceKey, url });
    });
    return () => {
      alive = false;
    };
  }, [src, mediaId, username, sourceKey]);

  const url = safeImageUrl(src ?? (resolved?.key === sourceKey ? resolved.url : null));
  const failed = !!url && failedUrl === url;

  if (url && !failed) {
    return (
      // eslint-disable-next-line @next/next/no-img-element -- media CDN URL, size fixed by prop
      <img
        src={url}
        alt=""
        aria-hidden="true"
        className="avatar avatar-img"
        style={{ width: size, height: size }}
        loading="lazy"
        onError={() => setFailedUrl(url)}
      />
    );
  }
  const color =
    AVATAR_COLORS[
      [...name].reduce((a, c) => a + c.charCodeAt(0), 0) % AVATAR_COLORS.length
    ];
  return (
    <span
      className="avatar"
      style={{ background: color, width: size, height: size, fontSize: size * 0.42 }}
      aria-hidden="true"
    >
      {name.trim().charAt(0).toUpperCase() || "V"}
    </span>
  );
}
