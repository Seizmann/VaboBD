"use client";

// GitHub-style OAuth consent: an MCP client asked for access, the backend
// validated the request and sent the logged-in user here. Allow issues a
// one-time code back to the client; Deny returns access_denied.
import { useEffect, useState } from "react";
import { useSearchParams } from "next/navigation";
import { ApiError, apiPost, apiRequest } from "@/lib/api";
import { PostListSkeleton } from "@/components/skeletons";

interface ConsentRequest {
  request_id: string;
  client_name: string;
  scopes: string[];
  username: string;
  can_approve: boolean;
}

const SCOPE_LABELS: Record<string, string> = {
  "mcp:read": "VaboBD-র post পড়তে ও খুঁজতে পারবে",
  "mcp:write": "Official account থেকে post publish করতে ও ছবি upload করতে পারবে",
};

export function ConsentCard() {
  const params = useSearchParams();
  const requestId = params.get("request_id") ?? "";
  const [info, setInfo] = useState<ConsentRequest | null>(null);
  const [error, setError] = useState(
    requestId ? "" : "অনুরোধটি পাওয়া যায়নি। App থেকে আবার চেষ্টা করুন।",
  );
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (!requestId) return;
    apiRequest<ConsentRequest>("GET", `/api/v1/oauth/requests/${requestId}`)
      .then(setInfo)
      .catch((e) =>
        setError(e instanceof ApiError ? e.message : "কিছু একটা ভুল হয়েছে।"),
      );
  }, [requestId]);

  async function decide(action: "approve" | "deny") {
    if (busy) return;
    setBusy(true);
    setError("");
    try {
      const res = await apiPost<{ redirect_url: string }>(
        `/api/v1/oauth/requests/${requestId}/${action}`,
        {},
      );
      window.location.assign(res.redirect_url);
    } catch (e) {
      setError(e instanceof ApiError ? e.message : "কিছু একটা ভুল হয়েছে।");
      setBusy(false);
    }
  }

  if (error && !info) {
    return (
      <>
        <h1 className="page-title" style={{ marginTop: 0 }}>অনুমতি</h1>
        <div className="form-error" role="alert">{error}</div>
      </>
    );
  }
  if (!info) return <PostListSkeleton rows={2} />;

  return (
    <>
      <h1 className="page-title" style={{ marginTop: 0 }}>অনুমতি দিন</h1>
      <p>
        <strong>{info.client_name}</strong> আপনার VaboBD account (
        <strong>@{info.username}</strong>) ব্যবহারের অনুমতি চাইছে।
      </p>
      <ul>
        {info.scopes.map((scope) => (
          <li key={scope}>{SCOPE_LABELS[scope] ?? scope}</li>
        ))}
      </ul>
      {info.can_approve ? (
        <p>Allow করলেই app-টি এই অনুমতি পেয়ে যাবে। যেকোনো সময় token বাতিল করা যাবে।</p>
      ) : (
        <div className="form-error" role="alert">
          MCP access শুধু admin account থেকে দেওয়া যায়, কারণ post official
          account থেকে publish হয়। Admin account দিয়ে login করে আবার চেষ্টা করুন।
        </div>
      )}
      {error ? <div className="form-error" role="alert">{error}</div> : null}
      <div style={{ display: "flex", gap: 12 }}>
        <button
          className="primary-btn"
          type="button"
          disabled={busy || !info.can_approve}
          onClick={() => decide("approve")}
        >
          {busy ? "অপেক্ষা করুন..." : "Allow করুন"}
        </button>
        <button
          className="primary-btn"
          type="button"
          disabled={busy}
          onClick={() => decide("deny")}
          style={{ background: "transparent", color: "inherit", border: "1px solid currentColor" }}
        >
          Deny
        </button>
      </div>
    </>
  );
}
