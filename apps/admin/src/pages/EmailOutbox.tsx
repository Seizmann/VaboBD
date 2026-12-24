import { useCallback, useState } from "react";
import { apiRequest, listFrom, nextCursorFrom } from "../lib/api";
import { formatCount, formatDateTime, label, STATUS_LABELS } from "../lib/helpers";
import { usePagedList } from "../lib/useAsync";
import { Alert, Badge, Empty, LoadMore, Loading, PageTitle, statusTone } from "../components/ui";

interface OutboxEmail {
  id: string;
  to_email: string;
  template: string;
  status: string;
  attempts?: number;
  last_error?: string | null;
  provider_message_id?: string | null;
  next_attempt_at?: string | null;
  sent_at?: string | null;
  created_at?: string;
}

export default function EmailOutbox() {
  const [status, setStatus] = useState("");
  const loader = useCallback(
    async (cursor: string | null) => {
      const q = new URLSearchParams({ limit: "50" });
      if (status) q.set("status", status);
      if (cursor) q.set("cursor", cursor);
      const data = await apiRequest<unknown>("GET", `/api/v1/admin/email-outbox?${q}`);
      return {
        items: listFrom<OutboxEmail>(data, "emails", "outbox", "email_outbox", "messages"),
        nextCursor: nextCursorFrom(data),
      };
    },
    [status],
  );
  const {
    items: emails,
    error,
    loading,
    loadingMore,
    nextCursor,
    reload,
    loadMore,
  } = usePagedList(loader);

  return (
    <section>
      <PageTitle title="Email outbox">
        <button className="btn btn-ghost" onClick={() => void reload()}>
          Refresh
        </button>
      </PageTitle>
      <div className="action-row">
        <label className="field-label" htmlFor="outbox-status">অবস্থা</label>
        <select
          id="outbox-status"
          className="input"
          value={status}
          onChange={(e) => setStatus(e.target.value)}
        >
          <option value="">সব</option>
          <option value="queued">Queue-তে</option>
          <option value="sending">পাঠানো হচ্ছে</option>
          <option value="sent">পাঠানো হয়েছে</option>
          <option value="failed">ব্যর্থ</option>
        </select>
      </div>

      {error && <Alert kind="error">{error}</Alert>}
      {loading && !emails && <Loading />}
      {emails && emails.length === 0 && <Empty text="এই অবস্থায় কোনো email নেই।" />}
      {emails && emails.length > 0 && (
        <div className="table-wrap card">
          <table className="table">
            <thead>
              <tr>
                <th>সময়</th>
                <th>প্রাপক</th>
                <th>Template</th>
                <th>অবস্থা</th>
                <th>চেষ্টা</th>
                <th>শেষ error / পাঠানোর সময়</th>
              </tr>
            </thead>
            <tbody>
              {emails.map((e) => (
                <tr key={e.id}>
                  <td className="nowrap">{formatDateTime(e.created_at)}</td>
                  <td className="wrap-anywhere">{e.to_email}</td>
                  <td className="mono">{e.template}</td>
                  <td>
                    <Badge tone={statusTone(e.status)}>{label(STATUS_LABELS, e.status)}</Badge>
                  </td>
                  <td>{typeof e.attempts === "number" ? formatCount(e.attempts) : "—"}</td>
                  <td className="wrap-anywhere">
                    {e.last_error ||
                      (e.sent_at ? `পাঠানো ${formatDateTime(e.sent_at)}` : "—")}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <LoadMore nextCursor={nextCursor} loadingMore={loadingMore} onClick={loadMore} />
    </section>
  );
}
