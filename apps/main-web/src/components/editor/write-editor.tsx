"use client";

// /write — animated block editor (roadmap step 8, REQUIREMENT §6.2).
// Block list UI; text blocks edit through Tiptap; live preview renders the
// exact published <Blocks> component. Autosave draft via posts API.
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import {
  BLOCK_LABELS,
  BLOCK_TYPES,
  createBlock,
  parseTags,
  serializeBlocks,
  type Block,
  type BlockType,
} from "@vabobd/blocks";
import {
  ApiError,
  apiRequest,
  fetchMe,
  type Category,
  type Me,
  type Post,
} from "@/lib/api";
import { Blocks } from "@/components/blocks";
import { expirePostCache } from "@/app/actions";
import { EditorSkeleton } from "@/components/skeletons";
import { toast } from "@/lib/toast";
import { BlockFields, BlockStyleControls, ImageUpload, type EditorBlock } from "./block-fields";

let uid = 0;
const withId = (b: Block): EditorBlock => ({ ...b, _id: `b${++uid}-${Date.now()}` });

type SaveState = "idle" | "dirty" | "saving" | "saved" | "error" | "needs-meta";
const SAVE_LABEL: Record<SaveState, string> = {
  idle: "",
  dirty: "পরিবর্তন সেভ হয়নি…",
  saving: "সেভ হচ্ছে…",
  saved: "সেভ হয়েছে ✓",
  error: "সেভ ব্যর্থ — আবার Draft সেভ চাপুন",
  "needs-meta": "শিরোনাম ও category দিলে auto-save হবে",
};

interface DraftBackup {
  title: string; category: string; tags: string; excerpt: string;
  featured: { id: string; url: string } | null; blocks: Block[];
}

export function WriteEditor() {
  const router = useRouter();
  const params = useSearchParams();
  const draftId = params.get("draft");

  const [me, setMe] = useState<Me | null | undefined>(undefined);
  const [categories, setCategories] = useState<Category[]>([]);
  const [postId, setPostId] = useState<string | null>(draftId);
  const [status, setStatus] = useState<string>("draft");
  const [title, setTitle] = useState("");
  const [category, setCategory] = useState("");
  const [tagsInput, setTagsInput] = useState("");
  const [excerpt, setExcerpt] = useState("");
  const [featured, setFeatured] = useState<{ id: string; url: string } | null>(null);
  const [blocks, setBlocks] = useState<EditorBlock[]>([withId(createBlock("paragraph"))]);
  const [view, setView] = useState<"edit" | "preview" | "split">("split");
  const [saveState, setSaveState] = useState<SaveState>("idle");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [publishedSlug, setPublishedSlug] = useState("");
  const [busy, setBusy] = useState(false);
  const [dragIndex, setDragIndex] = useState<number | null>(null);
  const [loaded, setLoaded] = useState(false);

  const stateRef = useRef({ title, category, tagsInput, excerpt, featured, blocks, postId });
  useEffect(() => {
    stateRef.current = { title, category, tagsInput, excerpt, featured, blocks, postId };
  });
  const savingRef = useRef(false);
  const dirtyRef = useRef(false);

  const backupKey = `vabobd-write-${draftId ?? "new"}`;

  const save = useCallback(async (): Promise<string | null> => {
    const s = stateRef.current;
    if (!s.title.trim() || !s.category) {
      setSaveState("needs-meta");
      return s.postId;
    }
    if (savingRef.current) return s.postId;
    const { tags, error: tagError } = parseTags(s.tagsInput);
    if (tagError) {
      setError(tagError);
      setSaveState("error");
      return s.postId;
    }
    savingRef.current = true;
    setSaveState("saving");
    const payload = {
      title: s.title.trim(),
      category_slug: s.category,
      tags,
      excerpt: s.excerpt.trim(),
      featured_media_id: s.featured?.id ?? null,
      block_json: serializeBlocks(s.blocks),
    };
    try {
      let id = s.postId;
      if (id) {
        const data = await apiRequest<{ post: Post }>(
          "PATCH",
          `/api/v1/posts/${id}`,
          payload,
        );
        // Editing a live post: expire its cached article body so the
        // change is visible immediately, not after the 60s window.
        if (data.post?.status === "published" && data.post.slug) {
          setPublishedSlug(data.post.slug);
          await expirePostCache(data.post.slug).catch(() => {});
          router.refresh();
        }
      } else {
        const data = await apiRequest<{ post: Post }>("POST", "/api/v1/posts", payload);
        id = data.post.id;
        setPostId(id);
        router.replace(`/write?draft=${id}`, { scroll: false });
      }
      dirtyRef.current = false;
      setSaveState("saved");
      setError("");
      return id;
    } catch (err) {
      // Keep dirty so blur/autosave (or the save button) retries without a
      // reload; apiRequest times out after 15s, so a hung save lands here
      // instead of wedging savingRef forever.
      dirtyRef.current = true;
      setSaveState("error");
      setError(
        err instanceof ApiError
          ? `${err.message} আবার “Draft সেভ করুন” চাপলেই retry হবে।`
          : "সেভ করা যায়নি। আবার “Draft সেভ করুন” চাপলেই retry হবে।",
      );
      return s.postId;
    } finally {
      savingRef.current = false;
    }
  }, [router]);

  // Autosave timer (5s after last change); see lib/editor createDebouncer
  // for the tested primitive this mirrors.
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const debouncer = useMemo(
    () => ({
      schedule: () => {
        if (timerRef.current) clearTimeout(timerRef.current);
        timerRef.current = setTimeout(() => void save(), 5000);
      },
      flush: () => {
        if (timerRef.current) clearTimeout(timerRef.current);
        timerRef.current = null;
        void save();
      },
      cancel: () => {
        if (timerRef.current) clearTimeout(timerRef.current);
        timerRef.current = null;
      },
    }),
    [save],
  );

  const markDirty = useCallback(() => {
    if (!loaded) return;
    dirtyRef.current = true;
    setSaveState((prev) => (prev === "saving" ? prev : "dirty"));
    debouncer.schedule();
  }, [debouncer, loaded]);

  // Session + categories + draft/backup load.
  useEffect(() => {
    let alive = true;
    (async () => {
      const who = await fetchMe();
      if (!alive) return;
      if (!who) {
        router.replace("/login?next=/write");
        return;
      }
      setMe(who);
      apiRequest<{ categories: Category[] }>("GET", "/api/v1/categories")
        .then((d) => alive && setCategories(d.categories ?? []))
        .catch(() => alive && setError("Category তালিকা আনা যায়নি।"));
      if (draftId) {
        try {
          const data = await apiRequest<{ post: Post }>("GET", `/api/v1/me/posts/${draftId}`);
          if (!alive) return;
          const p = data.post;
          setTitle(p.title);
          setCategory(p.category.slug);
          setTagsInput((p.tags ?? []).join(", "));
          setExcerpt(p.excerpt ?? "");
          setStatus(p.status ?? "draft");
          if (p.block_json?.length) setBlocks(p.block_json.map(withId));
          if (p.featured_media_id) {
            const media = await apiRequest<{ media: { url: string } }>(
              "GET", `/api/v1/media/${p.featured_media_id}`,
            ).catch(() => null);
            if (alive && media) setFeatured({ id: p.featured_media_id, url: media.media.url });
          }
          if (p.status === "rejected" && p.rejection_reason) {
            setNotice(`আগেরবার ফেরত পাঠানো হয়েছে: ${p.rejection_reason}`);
          }
        } catch (err) {
          if (alive) setError(err instanceof ApiError ? err.message : "Draft আনা যায়নি।");
        }
      } else {
        try {
          const raw = localStorage.getItem(backupKey);
          if (raw) {
            const b = JSON.parse(raw) as DraftBackup;
            if (b.title || b.blocks?.length > 1) {
              setTitle(b.title); setCategory(b.category); setTagsInput(b.tags);
              setExcerpt(b.excerpt); setFeatured(b.featured);
              if (b.blocks?.length) setBlocks(b.blocks.map(withId));
              setNotice("আগের অসমাপ্ত লেখা ফিরিয়ে আনা হয়েছে।");
            }
          }
        } catch { /* backup is best-effort */ }
      }
      if (alive) setLoaded(true);
    })();
    return () => { alive = false; };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [draftId]);

  // localStorage backup on every change (unsaved content safety net).
  useEffect(() => {
    if (!loaded) return;
    const backup: DraftBackup = {
      title, category, tags: tagsInput, excerpt, featured,
      blocks: serializeBlocks(blocks),
    };
    try { localStorage.setItem(backupKey, JSON.stringify(backup)); } catch { /* full/blocked */ }
  }, [loaded, title, category, tagsInput, excerpt, featured, blocks, backupKey]);

  useEffect(() => () => debouncer.cancel(), [debouncer]);

  const patchBlock = (i: number, patch: Partial<Block>) => {
    setBlocks((bs) => bs.map((b, j) => (j === i ? { ...b, ...patch } : b)));
    markDirty();
  };
  const addBlock = (type: BlockType, at: number) => {
    setBlocks((bs) => [...bs.slice(0, at), withId(createBlock(type)), ...bs.slice(at)]);
    markDirty();
  };
  const moveBlock = (from: number, to: number) => {
    if (to < 0 || to >= blocks.length || from === to) return;
    setBlocks((bs) => {
      const next = [...bs];
      const [item] = next.splice(from, 1);
      next.splice(to, 0, item);
      return next;
    });
    markDirty();
  };

  const submit = async () => {
    setBusy(true);
    setError("");
    setNotice("");
    try {
      debouncer.cancel();
      const id = await save();
      if (!id) {
        setError("আগে শিরোনাম ও category দিয়ে draft সেভ করুন।");
        return;
      }
      const data = await apiRequest<{ post: Post }>("POST", `/api/v1/posts/${id}/submit`, {});
      setStatus(data.post.status ?? "");
      try { localStorage.removeItem(backupKey); } catch { /* ignore */ }
      if (data.post.status === "published") {
        setPublishedSlug(data.post.slug);
        setNotice("প্রকাশিত হয়েছে!");
        toast("পোস্ট প্রকাশিত হয়েছে।");
        // Lists/counts are no-store; expiring the article tag plus a
        // router refresh makes the post appear everywhere right away
        // (home, category, tag, author profile, my-posts).
        await expirePostCache(data.post.slug).catch(() => {});
        router.refresh();
      } else {
        setNotice("জমা হয়েছে — moderator review-এর পর প্রকাশিত হবে।");
        toast("পোস্ট জমা হয়েছে।");
        router.refresh();
      }
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "জমা দেওয়া যায়নি।");
    } finally {
      setBusy(false);
    }
  };

  if (me === undefined) return <EditorSkeleton />;
  if (!me) return null;

  const previewBlocks = serializeBlocks(blocks);

  return (
    <div className="write-page">
      <div className="write-head">
        <h1 className="page-title" style={{ margin: 0 }}>লিখুন</h1>
        <span className="write-save-state" aria-live="polite">{SAVE_LABEL[saveState]}</span>
        <div className="write-view-toggle" role="group" aria-label="দেখার ধরন">
          {(["edit", "split", "preview"] as const).map((v) => (
            <button key={v} type="button" aria-pressed={view === v}
              className={view === v ? "active" : ""} onClick={() => setView(v)}>
              {v === "edit" ? "লেখা" : v === "split" ? "পাশাপাশি" : "Preview"}
            </button>
          ))}
        </div>
      </div>

      {!me.email_verified ? (
        <p className="form-error" role="alert">
          Email verify করা হয়নি — verify না করলে পোস্ট সেভ/জমা হবে না।{" "}
          <Link href="/verify-email">Verify করুন</Link>
        </p>
      ) : null}
      {status === "pending" ? <p className="form-success">এই পোস্ট review-তে আছে।</p> : null}
      {notice ? (
        <p className="form-success" role="status">
          {notice}{" "}
          {publishedSlug ? (
            <>
              <Link href={`/post/${publishedSlug}`} style={{ fontWeight: 700 }}>
                পোস্টটি দেখুন
              </Link>{" "}
              ·{" "}
              <Link href="/" style={{ fontWeight: 700 }}>
                হোমে দেখুন
              </Link>
            </>
          ) : null}
        </p>
      ) : null}
      {error ? <p className="form-error" role="alert">{error}</p> : null}

      <div className={`write-grid view-${view}`}>
        <section className="write-editor" aria-label="Editor" onBlur={() => { if (dirtyRef.current) debouncer.flush(); }}>
          <label className="ed-field">
            <span>শিরোনাম *</span>
            <input
              className="write-title-input"
              value={title}
              placeholder="পোস্টের শিরোনাম"
              onChange={(e) => { setTitle(e.target.value); markDirty(); }}
            />
          </label>
          <div className="write-meta">
            <label className="ed-field">
              <span>Category *</span>
              <select value={category} onChange={(e) => { setCategory(e.target.value); markDirty(); }}>
                <option value="">বেছে নিন…</option>
                {categories.map((c) => (
                  <option key={c.slug} value={c.slug}>{c.name}</option>
                ))}
              </select>
            </label>
            <label className="ed-field">
              <span>Tag (কমা দিয়ে, English, সর্বোচ্চ ১০)</span>
              <input value={tagsInput} placeholder="bkash, tips" onChange={(e) => { setTagsInput(e.target.value); markDirty(); }} />
            </label>
          </div>
          <label className="ed-field">
            <span>সংক্ষিপ্ত বিবরণ (excerpt, ঐচ্ছিক)</span>
            <textarea rows={2} value={excerpt} onChange={(e) => { setExcerpt(e.target.value); markDirty(); }} />
          </label>
          <div className="ed-field">
            <span>Featured ছবি (1200×630, OG image-ও এটাই)</span>
            <ImageUpload
              purpose="featured"
              url={featured?.url ?? ""}
              onUploaded={(m) => { setFeatured(m); markDirty(); }}
            />
            {featured ? (
              <button type="button" className="ed-mini" onClick={() => { setFeatured(null); markDirty(); }}>
                Featured ছবি সরান
              </button>
            ) : null}
          </div>

          <AddBlockMenu onAdd={(t) => addBlock(t, 0)} />
          {blocks.map((block, i) => (
            <div key={block._id}>
              <article
                className="ed-block"
                draggable
                onDragStart={() => setDragIndex(i)}
                onDragEnd={() => setDragIndex(null)}
                onDragOver={(e) => e.preventDefault()}
                onDrop={(e) => {
                  e.preventDefault();
                  if (dragIndex !== null) moveBlock(dragIndex, i);
                  setDragIndex(null);
                }}
              >
                <header className="ed-block-head">
                  <span className="ed-drag" title="টেনে সাজান" aria-hidden="true">⠿</span>
                  <strong>{BLOCK_LABELS[block.type as BlockType] ?? block.type}</strong>
                  <span className="ed-block-tools">
                    <button type="button" aria-label="উপরে নিন" onClick={() => moveBlock(i, i - 1)}>↑</button>
                    <button type="button" aria-label="নিচে নিন" onClick={() => moveBlock(i, i + 1)}>↓</button>
                    <button type="button" aria-label="নকল করুন" onClick={() => {
                      setBlocks((bs) => [...bs.slice(0, i + 1), withId({ ...block }), ...bs.slice(i + 1)]);
                      markDirty();
                    }}>⧉</button>
                    <button type="button" aria-label="মুছুন" onClick={() => {
                      setBlocks((bs) => bs.filter((_, j) => j !== i));
                      markDirty();
                    }}>✕</button>
                  </span>
                </header>
                <BlockFields block={block} onChange={(patch) => patchBlock(i, patch)} />
                <details className="ed-style-details">
                  <summary>Animation ও সাজ</summary>
                  <BlockStyleControls block={block} onChange={(patch) => patchBlock(i, patch)} />
                </details>
              </article>
              <AddBlockMenu onAdd={(t) => addBlock(t, i + 1)} />
            </div>
          ))}

          <div className="write-actions">
            <button type="button" className="like-btn" disabled={busy} onClick={() => { debouncer.cancel(); void save(); }}>
              Draft সেভ করুন
            </button>
            <button type="button" className="primary-btn" disabled={busy} onClick={() => void submit()}>
              {busy ? "জমা হচ্ছে…" : "জমা দিন"}
            </button>
            <Link href="/my-posts" className="like-btn">আমার পোস্ট</Link>
          </div>
        </section>

        <section className="write-preview" aria-label="Live preview">
          <p className="write-preview-label">Live preview — প্রকাশিত হলে যেমন দেখাবে</p>
          <div className="box-pad">
            {featured ? (
              // eslint-disable-next-line @next/next/no-img-element -- media CDN preview
              <img src={featured.url} alt="" className="write-preview-hero" />
            ) : null}
            <h1 className="post-title">{title || "শিরোনাম"}</h1>
            <div className="body-text">
              <Blocks blocks={previewBlocks} />
            </div>
          </div>
        </section>
      </div>
    </div>
  );
}

function AddBlockMenu({ onAdd }: { onAdd: (type: BlockType) => void }) {
  const [open, setOpen] = useState(false);
  return (
    <div className="ed-add">
      <button type="button" className="ed-add-btn" aria-expanded={open} onClick={() => setOpen(!open)}>
        + Block যোগ করুন
      </button>
      {open ? (
        <div className="ed-add-menu" role="menu">
          {BLOCK_TYPES.map((t) => (
            <button key={t} type="button" role="menuitem" onClick={() => { onAdd(t); setOpen(false); }}>
              {BLOCK_LABELS[t]}
            </button>
          ))}
        </div>
      ) : null}
    </div>
  );
}
