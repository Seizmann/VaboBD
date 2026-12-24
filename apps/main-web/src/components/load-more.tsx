"use client";

import { useState } from "react";
import { API_BASE, resolvePostImages, type Post } from "@/lib/api";
import { PostRow } from "./ui";

export function LoadMore({
  initialCursor,
  query,
  endpoint = "/api/v1/posts",
}: {
  initialCursor: string | null;
  query: Record<string, string>;
  endpoint?: string;
}) {
  const [extra, setExtra] = useState<Post[]>([]);
  const [cursor, setCursor] = useState(initialCursor);
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);

  if (!cursor && extra.length === 0) return null;
  return (
    <>
      {extra.length > 0 ? (
        <div className="post-list" style={{ marginTop: 14 }}>
          {extra.map((p) => (
            <PostRow key={p.id} post={p} />
          ))}
        </div>
      ) : null}
      {failed ? (
        <p className="form-note">আরও পোস্ট আনা যায়নি। আবার চেষ্টা করুন।</p>
      ) : null}
      {cursor ? (
        <button
          type="button"
          className="load-more"
          disabled={busy}
          onClick={async () => {
            setBusy(true);
            setFailed(false);
            try {
              const q = new URLSearchParams({ ...query, cursor, limit: "10" });
              const res = await fetch(`${API_BASE}${endpoint}?${q}`);
              if (!res.ok) throw new Error(String(res.status));
              const data = (await res.json()) as {
                posts: Post[];
                next_cursor: string | null;
              };
              // Client fetch skips the server-side withImages(), so resolve
              // featured_media_id -> image_url here or thumbs stay placeholders.
              const posts = await resolvePostImages(data.posts ?? []);
              setExtra((prev) => [...prev, ...posts]);
              setCursor(data.next_cursor);
            } catch {
              setFailed(true);
            } finally {
              setBusy(false);
            }
          }}
        >
          {busy ? "অপেক্ষা করুন..." : "আরও পোস্ট দেখুন"}
        </button>
      ) : null}
    </>
  );
}
