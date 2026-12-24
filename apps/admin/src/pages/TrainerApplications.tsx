import { useCallback, useState } from "react";
import { apiRequest, listFrom, nextCursorFrom, type Me } from "../lib/api";
import { formatDateTime, label, STATUS_LABELS } from "../lib/helpers";
import { usePagedList } from "../lib/useAsync";
import { Alert, Badge, Empty, LoadMore, Loading, PageTitle, runAction, statusTone } from "../components/ui";

interface TrainerApplication {
  id: string;
  user_id?: string;
  status: string;
  message?: string;
  review_reason?: string | null;
  created_at?: string;
  // Applicant identity may arrive nested or flat depending on the backend.
  user?: { username?: string; display_name?: string; email?: string };
  username?: string;
  display_name?: string;
  email?: string;
}

export default function TrainerApplications({ me }: { me: Me }) {
  const isAdmin = me.role === "admin";
  const [founding, setFounding] = useState<Record<string, boolean>>({});
  const [status, setStatus] = useState("pending");
  const [actionError, setActionError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [reasons, setReasons] = useState<Record<string, string>>({});

  const loader = useCallback(
    async (cursor: string | null) => {
      const q = new URLSearchParams({ limit: "50" });
      if (status) q.set("status", status);
      if (cursor) q.set("cursor", cursor);
      const data = await apiRequest<unknown>(
        "GET",
        `/api/v1/admin/trainer-applications?${q}`,
      );
      return {
        items: listFrom<TrainerApplication>(data, "applications", "trainer_applications"),
        nextCursor: nextCursorFrom(data),
      };
    },
    [status],
  );
  const {
    items: apps,
    error,
    loading,
    loadingMore,
    nextCursor,
    reload,
    loadMore,
  } = usePagedList(loader);

  return (
    <section>
      <PageTitle title="Trainer আবেদন" />
      {actionError && <Alert kind="error">{actionError}</Alert>}
      {notice && <Alert kind="success">{notice}</Alert>}
      {!isAdmin && (
        <Alert kind="info">Moderator হিসেবে আপনি শুধু দেখতে পারবেন; সিদ্ধান্ত নিতে admin লাগবে।</Alert>
      )}
      <div className="action-row">
        <label className="field-label" htmlFor="trainer-status">অবস্থা</label>
        <select
          id="trainer-status"
          className="input"
          value={status}
          onChange={(e) => setStatus(e.target.value)}
        >
          <option value="pending">অপেক্ষমাণ</option>
          <option value="approved">অনুমোদিত</option>
          <option value="rejected">প্রত্যাখ্যাত</option>
          <option value="">সব</option>
        </select>
      </div>

      {error && <Alert kind="error">{error}</Alert>}
      {loading && !apps && <Loading />}
      {apps && apps.length === 0 && <Empty text="এই অবস্থায় কোনো Trainer আবেদন নেই।" />}
      <div className="card-list">
        {apps?.map((a) => {
          const username = a.user?.username ?? a.username;
          const displayName = a.user?.display_name ?? a.display_name;
          const email = a.user?.email ?? a.email;
          const who = displayName || (username ? `@${username}` : email || a.user_id || "অজানা");
          return (
            <article className="card" key={a.id}>
              <div className="card-head">
                <h3 className="card-title">
                  {who}
                  {username && displayName ? <span className="muted"> @{username}</span> : null}
                </h3>
                <Badge tone={statusTone(a.status)}>{label(STATUS_LABELS, a.status)}</Badge>
              </div>
              <p className="muted">
                {email ? `${email} · ` : ""}
                {a.created_at ? `আবেদন ${formatDateTime(a.created_at)}` : ""}
              </p>
              {a.message && <p className="excerpt">{a.message}</p>}
              {a.review_reason && <p className="muted">Review note: {a.review_reason}</p>}
              {a.status === "pending" && isAdmin && (
                <>
                  <div className="action-row">
                    <label className="switch-label">
                      <input
                        type="checkbox"
                        checked={founding[a.id] ?? false}
                        onChange={(e) =>
                          setFounding({ ...founding, [a.id]: e.target.checked })
                        }
                      />
                      Founding Trainer হিসেবে
                    </label>
                    <button
                      className="btn btn-primary"
                      onClick={() => {
                        if (window.confirm(`${who}-কে Trainer হিসেবে অনুমোদন করবেন?`))
                          void runAction(
                            () =>
                              apiRequest(
                                "POST",
                                `/api/v1/admin/trainer-applications/${a.id}/approve`,
                                { founding: founding[a.id] ?? false },
                              ),
                            setActionError,
                            reload,
                            setNotice,
                            "Trainer আবেদন অনুমোদন করা হয়েছে।",
                          );
                      }}
                    >
                      অনুমোদন করুন
                    </button>
                  </div>
                  <div className="action-row">
                    <input
                      className="input grow"
                      placeholder="প্রত্যাখ্যানের কারণ (বাধ্যতামূলক)"
                      value={reasons[a.id] ?? ""}
                      onChange={(e) => setReasons({ ...reasons, [a.id]: e.target.value })}
                    />
                    <button
                      className="btn btn-danger"
                      onClick={() => {
                        const reason = (reasons[a.id] ?? "").trim();
                        if (!reason) {
                          setActionError("প্রত্যাখ্যানের কারণ লিখুন।");
                          return;
                        }
                        if (window.confirm(`${who}-এর আবেদন প্রত্যাখ্যান করবেন?`))
                          void runAction(
                            () =>
                              apiRequest(
                                "POST",
                                `/api/v1/admin/trainer-applications/${a.id}/reject`,
                                { reason },
                              ),
                            setActionError,
                            reload,
                            setNotice,
                            "Trainer আবেদন প্রত্যাখ্যান করা হয়েছে।",
                          );
                      }}
                    >
                      প্রত্যাখ্যান করুন
                    </button>
                  </div>
                </>
              )}
            </article>
          );
        })}
      </div>
      <LoadMore nextCursor={nextCursor} loadingMore={loadingMore} onClick={loadMore} />
    </section>
  );
}
