import { useCallback } from "react";
import { apiRequest, listFrom, nextCursorFrom } from "../lib/api";
import { formatDateTime } from "../lib/helpers";
import { usePagedList } from "../lib/useAsync";
import { Alert, Empty, LoadMore, Loading, PageTitle } from "../components/ui";

interface AuditEntry {
  id: string;
  action: string;
  entity_type?: string;
  entity_id?: string | null;
  actor_id?: string | null;
  actor_username?: string | null;
  actor?: { username?: string; display_name?: string } | null;
  metadata?: unknown;
  created_at?: string;
}

function metadataText(metadata: unknown): string {
  if (metadata === null || metadata === undefined) return "—";
  if (typeof metadata === "string") return metadata || "—";
  try {
    const text = JSON.stringify(metadata);
    return text === "{}" ? "—" : text;
  } catch {
    return "—";
  }
}

export default function AuditLog() {
  const loader = useCallback(async (cursor: string | null) => {
    const q = new URLSearchParams({ limit: "50" });
    if (cursor) q.set("cursor", cursor);
    const data = await apiRequest<unknown>("GET", `/api/v1/admin/audit-log?${q}`);
    return {
      items: listFrom<AuditEntry>(data, "entries", "audit_log", "logs", "audit"),
      nextCursor: nextCursorFrom(data),
    };
  }, []);
  const {
    items: entries,
    error,
    loading,
    loadingMore,
    nextCursor,
    reload,
    loadMore,
  } = usePagedList(loader);

  return (
    <section>
      <PageTitle title="Audit log">
        <button className="btn btn-ghost" onClick={() => void reload()}>
          Refresh
        </button>
      </PageTitle>
      {error && <Alert kind="error">{error}</Alert>}
      {loading && !entries && <Loading />}
      {entries && entries.length === 0 && <Empty text="কোনো audit entry নেই।" />}
      {entries && entries.length > 0 && (
        <div className="table-wrap card">
          <table className="table">
            <thead>
              <tr>
                <th>সময়</th>
                <th>কে</th>
                <th>কাজ</th>
                <th>Entity</th>
                <th>বিবরণ</th>
              </tr>
            </thead>
            <tbody>
              {entries.map((e) => (
                <tr key={e.id}>
                  <td className="nowrap">{formatDateTime(e.created_at)}</td>
                  <td>
                    {e.actor?.display_name ||
                      (e.actor?.username ? `@${e.actor.username}` : null) ||
                      (e.actor_username ? `@${e.actor_username}` : null) ||
                      e.actor_id ||
                      "—"}
                  </td>
                  <td className="mono">{e.action}</td>
                  <td className="mono">
                    {e.entity_type || "—"}
                    {e.entity_id ? ` · ${e.entity_id}` : ""}
                  </td>
                  <td className="mono wrap-anywhere">{metadataText(e.metadata)}</td>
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
