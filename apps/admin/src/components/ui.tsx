import type { ReactNode } from "react";

export function PageTitle({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <div className="page-head">
      <h1 className="page-title">{title}</h1>
      {children}
    </div>
  );
}

export function Alert({ kind, children }: { kind: "error" | "success" | "info"; children: ReactNode }) {
  return (
    <div className={`alert alert-${kind}`} role={kind === "error" ? "alert" : "status"}>
      {children}
    </div>
  );
}

/** Table-shaped shimmer skeleton (every admin list page uses this). */
export function Loading({ text = "লোড হচ্ছে…" }: { text?: string }) {
  return (
    <div role="status" aria-label={text}>
      <span className="sr-only">{text}</span>
      <div className="card skl-table" aria-hidden="true">
        {Array.from({ length: 6 }, (_, i) => (
          <div className="skl-row" key={i}>
            <span className="skl" style={{ width: "34%" }} />
            <span className="skl" style={{ width: "22%" }} />
            <span className="skl" style={{ width: "16%" }} />
            <span className="skl" style={{ width: "12%" }} />
          </div>
        ))}
      </div>
    </div>
  );
}

export function Empty({ text }: { text: string }) {
  return <div className="empty-state">{text}</div>;
}

export function Badge({ tone, children }: { tone?: "green" | "gold" | "red" | "muted"; children: ReactNode }) {
  return <span className={`badge badge-${tone ?? "muted"}`}>{children}</span>;
}

export function statusTone(status: string | undefined): "green" | "gold" | "red" | "muted" {
  switch (status) {
    case "active":
    case "published":
    case "approved":
    case "paid":
    case "resolved":
    case "sent":
      return "green";
    case "pending":
    case "open":
    case "reviewing":
    case "queued":
    case "sending":
    case "suspended":
      return "gold";
    case "banned":
    case "cancelled":
    case "rejected":
    case "failed":
    case "deleted":
      return "red";
    default:
      return "muted";
  }
}

export function LoadMore({
  nextCursor,
  loadingMore,
  onClick,
}: {
  nextCursor: string | null;
  loadingMore: boolean;
  onClick: () => Promise<void>;
}) {
  if (!nextCursor) return null;
  return (
    <div className="action-row">
      <button
        className="btn btn-ghost"
        disabled={loadingMore}
        onClick={() => void onClick()}
      >
        {loadingMore ? "লোড হচ্ছে…" : "আরও দেখুন"}
      </button>
    </div>
  );
}

/** Run an action, surface its error through setError, then reload the list. */
export async function runAction(
  action: () => Promise<unknown>,
  setError: (msg: string | null) => void,
  reload: () => Promise<void>,
  setNotice?: (msg: string | null) => void,
  notice?: string,
): Promise<void> {
  setError(null);
  try {
    await action();
    if (setNotice && notice) setNotice(notice);
    await reload();
  } catch (e) {
    setError(e instanceof Error ? e.message : "কিছু একটা ভুল হয়েছে।");
  }
}
