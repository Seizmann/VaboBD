"use client";

// /trainer/apply form + states. Contract: see lib/trainer.ts.
import { useCallback, useEffect, useState } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import {
  ApiError,
  apiRequest,
  fetchMe,
  formatDate,
  type Me,
  type Post,
} from "@/lib/api";
import {
  isApprovedTrainer,
  parseTrainerApplication,
  trainerStatusLabel,
  type TrainerApplication,
} from "@/lib/trainer";
import { PostListSkeleton } from "@/components/skeletons";

const POST_STATUS_LABEL: Record<string, string> = {
  draft: "Draft",
  pending: "Review-তে আছে",
  published: "প্রকাশিত",
  rejected: "ফেরত পাঠানো হয়েছে",
  hidden: "লুকানো",
};

export function TrainerApply() {
  const router = useRouter();
  const [me, setMe] = useState<Me | null | undefined>(undefined);
  const [application, setApplication] = useState<TrainerApplication | null>(null);
  const [posts, setPosts] = useState<Post[]>([]);
  const [message, setMessage] = useState("");
  const [samplePostId, setSamplePostId] = useState("");
  const [busy, setBusy] = useState(false);
  const [submitted, setSubmitted] = useState(false);
  const [error, setError] = useState("");

  const loadApplication = useCallback(async () => {
    try {
      const data = await apiRequest<unknown>("GET", "/api/v1/me/trainer-application");
      setApplication(parseTrainerApplication(data));
    } catch (err) {
      // 404 = no application yet (form shows). Anything else: still show
      // the form, but say the status could not be checked.
      if (!(err instanceof ApiError && err.status === 404)) {
        setError("আবেদনের অবস্থা যাচাই করা যায়নি। তবু আবেদন পাঠাতে পারবেন।");
      }
    }
  }, []);

  useEffect(() => {
    let alive = true;
    (async () => {
      const who = await fetchMe();
      if (!alive) return;
      if (!who) {
        router.replace("/login?next=/trainer/apply");
        return;
      }
      setMe(who);
      if (isApprovedTrainer(who.trainer_status)) return;
      await loadApplication();
      try {
        const data = await apiRequest<{ posts: Post[] }>("GET", "/api/v1/me/posts");
        if (alive) {
          const own = data.posts ?? [];
          // Published first: a sample reads best as a live post.
          setPosts([...own].sort((a, b) =>
            Number(b.status === "published") - Number(a.status === "published")));
        }
      } catch {
        /* sample select is optional */
      }
    })();
    return () => {
      alive = false;
    };
  }, [router, loadApplication]);

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    if (busy) return;
    if (!message.trim()) {
      setError("কেন Trainer হতে চান, সেটা লিখুন।");
      return;
    }
    setBusy(true);
    setError("");
    try {
      const data = await apiRequest<unknown>("POST", "/api/v1/me/trainer-application", {
        message: message.trim(),
        ...(samplePostId ? { sample_post_id: samplePostId } : {}),
      });
      setApplication(parseTrainerApplication(data) ?? { status: "pending", message: message.trim() });
      setSubmitted(true);
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        // Pending application or already Trainer: refresh and show that state.
        await loadApplication();
        setError(err.message);
      } else {
        setError(err instanceof ApiError ? err.message : "আবেদন পাঠানো যায়নি। আবার চেষ্টা করুন।");
      }
    } finally {
      setBusy(false);
    }
  }

  if (me === undefined) return <PostListSkeleton rows={3} />;
  if (!me) {
    return (
      <p>
        আবেদন করতে আগে <Link href="/login?next=/trainer/apply">login করুন</Link>।
      </p>
    );
  }

  if (isApprovedTrainer(me.trainer_status) || application?.status === "approved") {
    return (
      <div className="form-success" role="status">
        <p><b>আপনি ইতিমধ্যে Trainer।</b> আপনার published post থেকে Vabna earning হবে।</p>
        <p style={{ marginTop: 8 }}>
          <Link href="/wallet">ভাবনা (wallet) দেখুন</Link> · <Link href="/write">নতুন পোস্ট লিখুন</Link>
        </p>
      </div>
    );
  }

  if (submitted || application?.status === "pending" || me.trainer_status === "pending") {
    return (
      <div className="form-success" role="status">
        <p><b>{trainerStatusLabel("pending")}।</b></p>
        <p style={{ marginTop: 8 }}>
          {submitted
            ? "আবেদন পৌঁছেছে, ধন্যবাদ! Review শেষ হলে notification পাবেন। ততদিনে লিখতে থাকুন — ভালো post-ই সবচেয়ে বড় প্রমাণ।"
            : "আপনার আবেদন আমরা দেখছি। সিদ্ধান্ত হলে notification পাবেন।"}
        </p>
        {application?.created_at ? (
          <p style={{ marginTop: 8 }}>আবেদনের তারিখ: {formatDate(application.created_at)}</p>
        ) : null}
        {application?.message ? (
          <p style={{ marginTop: 8 }}>আপনার বার্তা: “{application.message}”</p>
        ) : null}
      </div>
    );
  }

  return (
    <>
      {!me.email_verified ? (
        <p className="form-error" role="alert">
          Email verify করা হয়নি — verify না করলে Trainer আবেদন পাঠানো যাবে না।{" "}
          <Link href="/verify-email">Verify করুন</Link>
        </p>
      ) : null}
      {application?.status === "rejected" ? (
        <p className="form-error" role="alert">
          {trainerStatusLabel("rejected")}।
          {application.rejection_reason ? ` কারণ: ${application.rejection_reason}` : ""}
          {" "}আরও কিছু ভালো post লিখে আবার আবেদন করতে পারেন।
        </p>
      ) : null}
      {error ? <p className="form-error" role="alert">{error}</p> : null}

      <form onSubmit={submit}>
        <div className="form-field">
          <label htmlFor="trainer-message">কেন Trainer হতে চান? কোন বিষয়ে লিখবেন?</label>
          <textarea
            id="trainer-message"
            value={message}
            onChange={(e) => setMessage(e.target.value)}
            maxLength={2000}
            placeholder="যেমন: আমি ৫ বছর ধরে mobile servicing করি। প্রতি সপ্তাহে নিজে test করা tips লিখব…"
            required
          />
        </div>
        <div className="form-field">
          <label htmlFor="trainer-sample">নমুনা post (ঐচ্ছিক)</label>
          <select
            id="trainer-sample"
            value={samplePostId}
            onChange={(e) => setSamplePostId(e.target.value)}
          >
            <option value="">নমুনা ছাড়াই আবেদন করুন</option>
            {posts.map((p) => (
              <option key={p.id} value={p.id}>
                {p.title || "(শিরোনাম ছাড়া)"} — {POST_STATUS_LABEL[p.status ?? "draft"] ?? p.status}
              </option>
            ))}
          </select>
          {posts.length === 0 ? (
            <p className="form-note" style={{ textAlign: "left" }}>
              এখনো নিজের post নেই — <Link href="/write">একটা post লিখে</Link> নমুনা হিসেবে দিলে আবেদন শক্ত হয়, তবে বাধ্যতামূলক নয়।
            </p>
          ) : null}
        </div>
        <button
          type="submit"
          className="primary-btn"
          disabled={busy || !me.email_verified || !message.trim()}
        >
          {busy ? "পাঠানো হচ্ছে…" : "Trainer আবেদন পাঠান"}
        </button>
      </form>
    </>
  );
}
