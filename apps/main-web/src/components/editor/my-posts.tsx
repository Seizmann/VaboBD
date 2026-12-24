"use client";

// /my-posts — own posts with status, edit links back into the editor.
import { useCallback, useEffect, useState } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { ApiError, apiRequest, fetchMe, formatDate, type Post } from "@/lib/api";
import { PostListSkeleton } from "@/components/skeletons";

const STATUS_LABEL: Record<string, string> = {
  draft: "Draft",
  pending: "Review-তে আছে",
  published: "প্রকাশিত",
  rejected: "ফেরত পাঠানো হয়েছে",
  hidden: "লুকানো",
};

export function MyPosts() {
  const router = useRouter();
  const [posts, setPosts] = useState<Post[] | null>(null);
  const [error, setError] = useState("");

  const load = useCallback(
    async (silent = false) => {
      const me = await fetchMe();
      if (!me) {
        router.replace("/login?next=/my-posts");
        return;
      }
      try {
        const data = await apiRequest<{ posts: Post[] }>("GET", "/api/v1/me/posts");
        setPosts(data.posts ?? []);
        setError("");
      } catch (err) {
        if (!silent) {
          setError(err instanceof ApiError ? err.message : "পোস্ট আনা যায়নি।");
          setPosts([]);
        }
      }
    },
    [router],
  );

  useEffect(() => {
    void (async () => {
      await load();
    })();
    // Moderation/publish elsewhere: refresh silently on return.
    const onFocus = () => void load(true);
    window.addEventListener("focus", onFocus);
    return () => window.removeEventListener("focus", onFocus);
  }, [load]);

  return (
    <div>
      <h1 className="page-title">আমার পোস্ট</h1>
      <p style={{ marginBottom: 18 }}>
        <Link href="/write" className="primary-btn">+ নতুন পোস্ট লিখুন</Link>{" "}
        <Link href="/trainer/apply" className="like-btn">Trainer হতে আবেদন</Link>
      </p>
      {error ? (
        <p className="form-error" role="alert">
          {error}{" "}
          <button type="button" className="report-link" onClick={() => void load()}>
            আবার চেষ্টা করুন
          </button>
        </p>
      ) : null}
      {posts === null ? (
        <PostListSkeleton rows={4} />
      ) : posts.length === 0 ? (
        <div className="empty-state">এখনো কোনো পোস্ট নেই। প্রথমটা লিখে ফেলুন!</div>
      ) : (
        <div className="post-list">
          {posts.map((p) => (
            <article className="post-row" key={p.id}>
              <div className="post-row-main">
                <h2 className="post-row-title">{p.title || "(শিরোনাম ছাড়া)"}</h2>
                <p className="post-row-meta">
                  {STATUS_LABEL[p.status ?? "draft"] ?? p.status} · {p.category.name} ·{" "}
                  {formatDate(p.updated_at)}
                </p>
                {p.status === "rejected" && p.rejection_reason ? (
                  <p className="ed-error">কারণ: {p.rejection_reason}</p>
                ) : null}
                <p className="my-post-actions">
                  <Link href={`/write?draft=${p.id}`}>সম্পাদনা</Link>
                  {p.status === "published" ? (
                    <Link href={`/post/${p.slug}`}>দেখুন</Link>
                  ) : null}
                </p>
              </div>
            </article>
          ))}
        </div>
      )}
    </div>
  );
}
