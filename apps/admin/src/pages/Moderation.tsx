import { useCallback, useState } from "react";
import { apiRequest, listFrom, nextCursorFrom, type Me } from "../lib/api";
import { formatDateTime, label, STATUS_LABELS } from "../lib/helpers";
import { useAsync, usePagedList } from "../lib/useAsync";
import { Alert, Badge, Empty, LoadMore, Loading, PageTitle, runAction, statusTone } from "../components/ui";

// Shapes verified in apps/main-backend/internal/posts (pendingQueue) and
// internal/engagement (listReports).
interface PendingPost {
  id: string;
  title: string;
  slug: string;
  excerpt?: string;
  status?: string;
  category?: { name: string; slug: string };
  tags?: string[];
  author?: { username: string; display_name: string };
  is_featured?: boolean;
  is_ai_generated?: boolean;
  created_at: string;
}

// Shape verified in apps/main-backend/internal/admin (listPosts).
interface PublishedPost {
  id: string;
  title: string;
  slug: string;
  status?: string;
  is_featured?: boolean;
  is_ai_generated?: boolean;
  view_count?: number;
  published_at?: string | null;
  author?: { username: string; display_name: string };
  category?: { name: string; slug: string };
}

interface Report {
  id: string;
  target_type: string;
  reason: string;
  details?: string;
  status: string;
  created_at: string;
  reporter_username?: string | null;
  post_slug?: string | null;
  post_title?: string | null;
  comment_excerpt?: string | null;
  target_username?: string | null;
  target_post_id?: string | null;
  target_comment_id?: string | null;
  target_user_id?: string | null;
}

const REPORT_REASONS: Record<string, string> = {
  copyright: "Copyright লঙ্ঘন",
  false_claim: "ভুল তথ্য",
  fraud: "প্রতারণা",
  spam: "Spam",
  harassment: "হয়রানি",
  other: "অন্যান্য",
};

export default function Moderation({ me }: { me: Me }) {
  const [actionError, setActionError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [reasons, setReasons] = useState<Record<string, string>>({});
  const [reportStatus, setReportStatus] = useState("open");
  const [reportNotes, setReportNotes] = useState<Record<string, string>>({});

  const loadPosts = useCallback(async () => {
    const data = await apiRequest<unknown>("GET", "/api/v1/moderation/pending");
    return listFrom<PendingPost>(data, "posts");
  }, []);
  const posts = useAsync(loadPosts);

  const loadReports = useCallback(async () => {
    const data = await apiRequest<unknown>(
      "GET",
      `/api/v1/moderation/reports?status=${encodeURIComponent(reportStatus)}&limit=50`,
    );
    return listFrom<Report>(data, "reports");
  }, [reportStatus]);
  const reports = useAsync(loadReports);

  const loadPublished = useCallback(async (cursor: string | null) => {
    const q = new URLSearchParams({ status: "published", limit: "50" });
    if (cursor) q.set("cursor", cursor);
    const data = await apiRequest<unknown>("GET", `/api/v1/admin/posts?${q}`);
    return { items: listFrom<PublishedPost>(data, "posts"), nextCursor: nextCursorFrom(data) };
  }, []);
  const published = usePagedList(loadPublished);

  // Featuring is moderator/admin work; the backend enforces the same gate.
  const canFeature = me.role === "admin" || me.role === "moderator";
  const reloadAll = async () => {
    await posts.reload();
    await published.reload();
  };
  const postAction = (id: string, verb: string, body: Record<string, unknown>, msg: string) =>
    runAction(
      () => apiRequest("POST", `/api/v1/moderation/posts/${id}/${verb}`, body),
      setActionError,
      reloadAll,
      setNotice,
      msg,
    );
  const featureToggle = (id: string, featured: boolean) =>
    postAction(
      id,
      "feature",
      { featured },
      featured ? "পোস্টটি featured করা হয়েছে।" : "পোস্টটির featured সরানো হয়েছে।",
    );

  return (
    <section>
      <PageTitle title="Moderation" />
      {actionError && <Alert kind="error">{actionError}</Alert>}
      {notice && <Alert kind="success">{notice}</Alert>}

      <h2 className="section-title">অপেক্ষমাণ পোস্ট</h2>
      {posts.error && <Alert kind="error">{posts.error}</Alert>}
      {posts.loading && !posts.data && <Loading />}
      {posts.data && posts.data.length === 0 && (
        <Empty text="কোনো পোস্ট review-এর অপেক্ষায় নেই।" />
      )}
      <div className="card-list">
        {posts.data?.map((p) => (
          <article className="card" key={p.id}>
            <div className="card-head">
              <h3 className="card-title">{p.title}</h3>
              <Badge tone={statusTone(p.status)}>{label(STATUS_LABELS, p.status ?? "pending")}</Badge>
              {p.is_ai_generated && <Badge tone="gold">AI</Badge>}
              {p.is_featured && <Badge tone="green">Featured</Badge>}
            </div>
            <p className="muted">
              {p.author ? `${p.author.display_name} (@${p.author.username})` : "অজানা লেখক"}
              {p.category ? ` · ${p.category.name}` : ""} · {formatDateTime(p.created_at)} · /post/{p.slug}
            </p>
            {p.excerpt && <p className="excerpt">{p.excerpt}</p>}
            <div className="action-row">
              <button
                className="btn btn-primary"
                onClick={() => void postAction(p.id, "approve", {}, "পোস্টটি প্রকাশ হয়েছে।")}
              >
                অনুমোদন করুন
              </button>
              <button
                className="btn btn-ghost"
                onClick={() => {
                  if (window.confirm("পোস্টটি লুকিয়ে ফেলবেন?"))
                    void postAction(p.id, "hide", {}, "পোস্টটি লুকানো হয়েছে।");
                }}
              >
                লুকান
              </button>
              {canFeature && (
                <button
                  className="btn btn-ghost"
                  onClick={() => void featureToggle(p.id, !p.is_featured)}
                >
                  {p.is_featured ? "Featured সরান" : "Featured করুন"}
                </button>
              )}
            </div>
            <div className="action-row">
              <input
                className="input grow"
                placeholder="প্রত্যাখ্যানের কারণ (বাধ্যতামূলক)"
                value={reasons[p.id] ?? ""}
                onChange={(e) => setReasons({ ...reasons, [p.id]: e.target.value })}
              />
              <button
                className="btn btn-danger"
                onClick={() => {
                  const reason = (reasons[p.id] ?? "").trim();
                  if (!reason) {
                    setActionError("প্রত্যাখ্যানের কারণ লিখুন।");
                    return;
                  }
                  if (window.confirm("পোস্টটি প্রত্যাখ্যান করবেন?"))
                    void postAction(p.id, "reject", { reason }, "পোস্টটি প্রত্যাখ্যান করা হয়েছে।");
                }}
              >
                প্রত্যাখ্যান করুন
              </button>
            </div>
          </article>
        ))}
      </div>

      <h2 className="section-title">প্রকাশিত পোস্ট</h2>
      {published.error && <Alert kind="error">{published.error}</Alert>}
      {published.loading && !published.items && <Loading />}
      {published.items && published.items.length === 0 && (
        <Empty text="কোনো প্রকাশিত পোস্ট নেই।" />
      )}
      <div className="card-list">
        {published.items?.map((p) => (
          <article className="card" key={p.id}>
            <div className="card-head">
              <h3 className="card-title">{p.title}</h3>
              <Badge tone={statusTone(p.status)}>{label(STATUS_LABELS, p.status ?? "published")}</Badge>
              {p.is_ai_generated && <Badge tone="gold">AI</Badge>}
              {p.is_featured && <Badge tone="green">Featured</Badge>}
            </div>
            <p className="muted">
              {p.author ? `${p.author.display_name} (@${p.author.username})` : "অজানা লেখক"}
              {p.category ? ` · ${p.category.name}` : ""} · {p.view_count ?? 0} views
              {p.published_at ? ` · ${formatDateTime(p.published_at)}` : ""} · /post/{p.slug}
            </p>
            {canFeature && (
              <div className="action-row">
                <button
                  className="btn btn-ghost"
                  onClick={() => void featureToggle(p.id, !p.is_featured)}
                >
                  {p.is_featured ? "Featured সরান" : "Featured করুন"}
                </button>
              </div>
            )}
          </article>
        ))}
      </div>
      <LoadMore
        nextCursor={published.nextCursor}
        loadingMore={published.loadingMore}
        onClick={published.loadMore}
      />

      <h2 className="section-title">Report</h2>
      <div className="action-row">
        <label className="field-label" htmlFor="report-status">অবস্থা</label>
        <select
          id="report-status"
          className="input"
          value={reportStatus}
          onChange={(e) => setReportStatus(e.target.value)}
        >
          <option value="open">খোলা</option>
          <option value="reviewing">দেখা হচ্ছে</option>
          <option value="resolved">সমাধান হয়েছে</option>
          <option value="dismissed">খারিজ</option>
        </select>
      </div>
      {reports.error && <Alert kind="error">{reports.error}</Alert>}
      {reports.loading && !reports.data && <Loading />}
      {reports.data && reports.data.length === 0 && (
        <Empty text="এই অবস্থায় কোনো report নেই।" />
      )}
      <div className="card-list">
        {reports.data?.map((r) => (
          <article className="card" key={r.id}>
            <div className="card-head">
              <h3 className="card-title">
                {label(REPORT_REASONS, r.reason)} — {r.target_type}
              </h3>
              <Badge tone={statusTone(r.status)}>{label(STATUS_LABELS, r.status)}</Badge>
            </div>
            <p className="muted">
              Report করেছেন {r.reporter_username ? `@${r.reporter_username}` : "অজানা"} ·{" "}
              {formatDateTime(r.created_at)}
            </p>
            {r.post_title && (
              <p>
                পোস্ট: {r.post_title}
                {r.post_slug ? ` (/post/${r.post_slug})` : ""}
              </p>
            )}
            {r.comment_excerpt && <p>মন্তব্য: “{r.comment_excerpt}”</p>}
            {r.target_username && <p>ব্যবহারকারী: @{r.target_username}</p>}
            {r.details && <p className="excerpt">{r.details}</p>}
            {(r.status === "open" || r.status === "reviewing") && (
              <>
                <div className="action-row">
                  <input
                    className="input grow"
                    placeholder="সমাধানের note (ঐচ্ছিক)"
                    value={reportNotes[r.id] ?? ""}
                    onChange={(e) => setReportNotes({ ...reportNotes, [r.id]: e.target.value })}
                  />
                </div>
                <div className="action-row">
                  <button
                    className="btn btn-primary"
                    onClick={() =>
                      void runAction(
                        () =>
                          apiRequest("POST", `/api/v1/moderation/reports/${r.id}/resolve`, {
                            status: "resolved",
                            note: (reportNotes[r.id] ?? "").trim(),
                          }),
                        setActionError,
                        reports.reload,
                        setNotice,
                        "Report-টির সমাধান করা হয়েছে।",
                      )
                    }
                  >
                    সমাধান করুন
                  </button>
                  <button
                    className="btn btn-ghost"
                    onClick={() =>
                      void runAction(
                        () =>
                          apiRequest("POST", `/api/v1/moderation/reports/${r.id}/resolve`, {
                            status: "dismissed",
                            note: (reportNotes[r.id] ?? "").trim(),
                          }),
                        setActionError,
                        reports.reload,
                        setNotice,
                        "Report-টি খারিজ করা হয়েছে।",
                      )
                    }
                  >
                    খারিজ করুন
                  </button>
                  {r.target_comment_id && (
                    <button
                      className="btn btn-danger"
                      onClick={() => {
                        if (window.confirm("মন্তব্যটি লুকিয়ে ফেলবেন?"))
                          void runAction(
                            () =>
                              apiRequest(
                                "POST",
                                `/api/v1/moderation/comments/${r.target_comment_id}/hide`,
                                {},
                              ),
                            setActionError,
                            reports.reload,
                            setNotice,
                            "মন্তব্যটি লুকানো হয়েছে।",
                          );
                      }}
                    >
                      মন্তব্য লুকান
                    </button>
                  )}
                  {r.target_post_id && (
                    <button
                      className="btn btn-danger"
                      onClick={() => {
                        if (window.confirm("পোস্টটি লুকিয়ে ফেলবেন?"))
                          void runAction(
                            () =>
                              apiRequest(
                                "POST",
                                `/api/v1/moderation/posts/${r.target_post_id}/hide`,
                                {},
                              ),
                            setActionError,
                            async () => {
                              await reports.reload();
                              await posts.reload();
                            },
                            setNotice,
                            "পোস্টটি লুকানো হয়েছে।",
                          );
                      }}
                    >
                      পোস্ট লুকান
                    </button>
                  )}
                </div>
              </>
            )}
          </article>
        ))}
      </div>
    </section>
  );
}
