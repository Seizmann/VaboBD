import { useCallback, useState } from "react";
import { apiRequest, listFrom, nextCursorFrom, type Me } from "../lib/api";
import {
  formatDateTime,
  label,
  ROLE_LABELS,
  STATUS_LABELS,
  TRAINER_LABELS,
  TRUST_LABELS,
} from "../lib/helpers";
import { usePagedList } from "../lib/useAsync";
import { Alert, Badge, Empty, LoadMore, Loading, PageTitle, runAction, statusTone } from "../components/ui";

interface AdminUser {
  id: string;
  email: string;
  username?: string;
  display_name?: string;
  role: string;
  status: string;
  trust_level?: string;
  trainer_status?: string;
  is_founding_trainer?: boolean;
  is_verified?: boolean;
  verified_at?: string | null;
  is_official?: boolean;
  email_verified?: boolean;
  totp_enabled?: boolean;
  approved_post_count?: number;
  created_at?: string;
  last_login_at?: string | null;
}

export default function Users({ me }: { me: Me }) {
  const [searchInput, setSearchInput] = useState("");
  const [search, setSearch] = useState("");
  const [actionError, setActionError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  const isAdmin = me.role === "admin";
  const [founding, setFounding] = useState<Record<string, boolean>>({});

  const loader = useCallback(
    async (cursor: string | null) => {
      const q = new URLSearchParams({ limit: "50" });
      if (search) q.set("search", search);
      if (cursor) q.set("cursor", cursor);
      const data = await apiRequest<unknown>("GET", `/api/v1/admin/users?${q}`);
      return { items: listFrom<AdminUser>(data, "users"), nextCursor: nextCursorFrom(data) };
    },
    [search],
  );
  const {
    items: users,
    error,
    loading,
    loadingMore,
    nextCursor,
    reload,
    loadMore,
  } = usePagedList(loader);

  const mutate = (
    action: () => Promise<unknown>,
    confirmText: string,
    noticeText: string,
  ) => {
    if (!window.confirm(confirmText)) return;
    void runAction(action, setActionError, reload, setNotice, noticeText);
  };
  const patch = (
    user: AdminUser,
    field: "role" | "status" | "trust-level",
    body: Record<string, unknown>,
    confirmText: string,
    noticeText: string,
  ) =>
    mutate(
      () => apiRequest("PATCH", `/api/v1/admin/users/${user.id}/${field}`, body),
      confirmText,
      noticeText,
    );

  return (
    <section>
      <PageTitle title="ব্যবহারকারী" />
      {actionError && <Alert kind="error">{actionError}</Alert>}
      {notice && <Alert kind="success">{notice}</Alert>}
      {!isAdmin && (
        <Alert kind="info">
          Moderator হিসেবে আপনি verified badge দিতে ও সরাতে পারবেন; বাকি
          সব বদলাতে admin লাগবে।
        </Alert>
      )}
      <form
        className="action-row"
        onSubmit={(e) => {
          e.preventDefault();
          setSearch(searchInput.trim());
        }}
      >
        <input
          className="input grow"
          placeholder="Email, username বা নাম দিয়ে খুঁজুন…"
          value={searchInput}
          onChange={(e) => setSearchInput(e.target.value)}
        />
        <button className="btn btn-primary" type="submit">খুঁজুন</button>
        {search && (
          <button
            className="btn btn-ghost"
            type="button"
            onClick={() => {
              setSearchInput("");
              setSearch("");
            }}
          >
            সব দেখুন
          </button>
        )}
      </form>

      {error && <Alert kind="error">{error}</Alert>}
      {loading && !users && <Loading />}
      {users && users.length === 0 && <Empty text="কোনো ব্যবহারকারী পাওয়া যায়নি।" />}
      <div className="card-list">
        {users?.map((u) => {
          const isSelf = u.id === me.id;
          const name = u.display_name || u.username || u.email;
          return (
            <article className="card" key={u.id}>
              <div className="card-head">
                <h3 className="card-title">
                  {name}
                  {u.username ? <span className="muted"> @{u.username}</span> : null}
                </h3>
                <Badge tone={u.role === "admin" ? "gold" : u.role === "moderator" ? "green" : "muted"}>
                  {label(ROLE_LABELS, u.role)}
                </Badge>
                <Badge tone={statusTone(u.status)}>{label(STATUS_LABELS, u.status)}</Badge>
                {u.is_founding_trainer && <Badge tone="gold">Founding Trainer</Badge>}
                {u.is_verified && <Badge tone="green">✓ Verified</Badge>}
                {u.is_official && <Badge tone="green">Official</Badge>}
              </div>
              <p className="muted">
                {u.email}
                {u.email_verified === false ? " · email verify হয়নি" : ""} ·{" "}
                {label(TRUST_LABELS, u.trust_level)} · {label(TRAINER_LABELS, u.trainer_status)}
                {u.created_at ? ` · যোগ দিয়েছেন ${formatDateTime(u.created_at)}` : ""}
                {u.last_login_at ? ` · শেষ login ${formatDateTime(u.last_login_at)}` : ""}
                {typeof u.approved_post_count === "number"
                  ? ` · অনুমোদিত পোস্ট ${u.approved_post_count}`
                  : ""}
                {u.totp_enabled ? " · 2FA চালু" : ""}
              </p>
              <div className="action-grid">
                <label className="field">
                  <span>Role</span>
                  <select
                    className="input"
                    value={u.role}
                    disabled={isSelf || !isAdmin}
                    title={isSelf ? "নিজের role বদলানো যাবে না" : undefined}
                    onChange={(e) =>
                      patch(
                        u,
                        "role",
                        { role: e.target.value },
                        `${name}-এর role “${label(ROLE_LABELS, e.target.value)}” করবেন?`,
                        "Role বদলানো হয়েছে।",
                      )
                    }
                  >
                    <option value="user">সাধারণ ব্যবহারকারী</option>
                    <option value="moderator">Moderator</option>
                    <option value="admin">Admin</option>
                  </select>
                </label>
                <label className="field">
                  <span>অবস্থা</span>
                  <select
                    className="input"
                    value={u.status}
                    disabled={isSelf || !isAdmin}
                    title={isSelf ? "নিজের অবস্থা বদলানো যাবে না" : undefined}
                    onChange={(e) =>
                      patch(
                        u,
                        "status",
                        { status: e.target.value },
                        `${name}-এর অবস্থা “${label(STATUS_LABELS, e.target.value)}” করবেন?`,
                        "অবস্থা বদলানো হয়েছে।",
                      )
                    }
                  >
                    <option value="active">সক্রিয়</option>
                    <option value="suspended">স্থগিত</option>
                    <option value="banned">নিষিদ্ধ</option>
                  </select>
                </label>
                <label className="field">
                  <span>Trust level</span>
                  <select
                    className="input"
                    disabled={!isAdmin}
                    value={u.trust_level ?? "new"}
                    onChange={(e) =>
                      patch(
                        u,
                        "trust-level",
                        { trust_level: e.target.value },
                        `${name}-এর trust level “${label(TRUST_LABELS, e.target.value)}” করবেন?`,
                        "Trust level বদলানো হয়েছে।",
                      )
                    }
                  >
                    <option value="new">নতুন</option>
                    <option value="trusted">বিশ্বস্ত (trusted)</option>
                  </select>
                </label>
                <div className="field">
                  <span>Trainer badge</span>
                  {u.trainer_status === "approved" ? (
                    <button
                      className="btn btn-danger"
                      disabled={!isAdmin}
                      onClick={() =>
                        mutate(
                          () =>
                            apiRequest("DELETE", `/api/v1/admin/users/${u.id}/trainer-badge`),
                          `${name}-এর Trainer badge বাতিল করবেন? Founding Trainer badge থাকলে সেটি থেকে যাবে।`,
                          "Trainer badge বাতিল করা হয়েছে।",
                        )
                      }
                    >
                      Badge বাতিল করুন
                    </button>
                  ) : (
                    <>
                      <label className="switch-label">
                        <input
                          type="checkbox"
                          disabled={!isAdmin}
                          checked={founding[u.id] ?? false}
                          onChange={(e) =>
                            setFounding({ ...founding, [u.id]: e.target.checked })
                          }
                        />
                        Founding Trainer হিসেবে
                      </label>
                      <button
                        className="btn btn-primary"
                        disabled={!isAdmin}
                        onClick={() =>
                          mutate(
                            () =>
                              apiRequest("POST", `/api/v1/admin/users/${u.id}/trainer-badge`, {
                                founding: founding[u.id] ?? false,
                              }),
                            `${name}-কে Trainer badge দেবেন?`,
                            "Trainer badge দেওয়া হয়েছে।",
                          )
                        }
                      >
                        Badge দিন
                      </button>
                    </>
                  )}
                </div>
                <div className="field">
                  <span>Verified badge</span>
                  {u.is_verified ? (
                    <button
                      className="btn btn-danger"
                      onClick={() =>
                        mutate(
                          () =>
                            apiRequest("DELETE", `/api/v1/admin/users/${u.id}/verified-badge`),
                          `${name}-এর verified badge সরিয়ে নেবেন?`,
                          "Verified badge সরিয়ে নেওয়া হয়েছে।",
                        )
                      }
                    >
                      Badge সরান
                    </button>
                  ) : (
                    <button
                      className="btn btn-primary"
                      onClick={() =>
                        mutate(
                          () =>
                            apiRequest("POST", `/api/v1/admin/users/${u.id}/verified-badge`),
                          `${name}-কে verified badge দেবেন? নামের পাশে সবুজ badge দেখাবে।`,
                          "Verified badge দেওয়া হয়েছে।",
                        )
                      }
                    >
                      Verified করুন
                    </button>
                  )}
                  {u.is_verified && u.verified_at ? (
                    <span className="muted">
                      {formatDateTime(u.verified_at)} থেকে verified
                    </span>
                  ) : null}
                </div>
              </div>
            </article>
          );
        })}
      </div>
      <LoadMore nextCursor={nextCursor} loadingMore={loadingMore} onClick={loadMore} />
    </section>
  );
}
