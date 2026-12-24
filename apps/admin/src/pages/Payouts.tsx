import { useCallback, useEffect, useState } from "react";
import { apiRequest } from "../lib/api";
import {
  PAYOUT_METHOD_LABELS,
  PAYOUT_QUEUE_TABS,
  PAYOUT_STATUS_LABELS,
  formatCount,
  formatDateTime,
  formatPoisha,
  formatVabna,
  label,
} from "../lib/helpers";
import { Alert, Badge, Empty, Loading, PageTitle, statusTone } from "../components/ui";

interface Payout {
  id: string;
  method_type: string;
  masked_value: string;
  amount_vabna: number;
  locked_rate_poisha_per_100_vabna: number;
  bdt_amount_poisha: number;
  status: string;
  transaction_id: string | null;
  rejection_reason: string | null;
  created_at: string;
  username?: string;
  display_name?: string;
  email?: string;
  account_number?: string;
  account_name?: string;
  bank_name?: string;
  branch_name?: string;
}

// Payout queue (step 14). Admin-only page (nav hidden for moderators,
// API returns 403 for them anyway). Payment is manual: approve, pay
// from the bKash/Nagad/Rocket app or bank using the full destination
// from the detail view, then complete with the TrxID/reference.
export default function Payouts() {
  const [tab, setTab] = useState<string>("pending");
  const [payouts, setPayouts] = useState<Payout[]>([]);
  const [counts, setCounts] = useState<Record<string, number>>({});
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [busyID, setBusyID] = useState("");
  const [detail, setDetail] = useState<Payout | null>(null);
  const [references, setReferences] = useState<Record<string, string>>({});
  const [reasons, setReasons] = useState<Record<string, string>>({});

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const data = await apiRequest<{ payouts: Payout[]; counts: Record<string, number> }>(
        "GET",
        `/api/v1/admin/payouts?status=${encodeURIComponent(tab)}&limit=50`,
      );
      setPayouts(data.payouts ?? []);
      setCounts(data.counts ?? {});
      setError("");
    } catch (e) {
      setError(e instanceof Error ? e.message : "লোড করা যায়নি।");
    } finally {
      setLoading(false);
    }
  }, [tab]);

  useEffect(() => {
    void load();
  }, [load]);

  const act = async (payout: Payout, action: "approve" | "complete" | "reject") => {
    setError("");
    setNotice("");
    let body: Record<string, unknown> = {};
    if (action === "complete") {
      const reference = (references[payout.id] ?? "").trim();
      if (!reference) {
        setError("আগে টাকা পাঠিয়ে Transaction ID (TrxID) লিখুন, তারপর সম্পন্ন করুন।");
        return;
      }
      body = { transaction_id: reference };
    }
    if (action === "reject") {
      const reason = (reasons[payout.id] ?? "").trim();
      if (!reason) {
        setError("প্রত্যাখ্যানের কারণ লিখুন (ব্যবহারকারী দেখতে পাবেন, ভাবনা ফেরত যাবে)।");
        return;
      }
      body = { reason };
    }
    setBusyID(payout.id);
    try {
      await apiRequest("POST", `/api/v1/admin/payouts/${payout.id}/${action}`, body);
      setNotice(
        action === "approve"
          ? "Payout অনুমোদিত হলো। এখন টাকা পাঠিয়ে TrxID দিয়ে সম্পন্ন করুন।"
          : action === "complete"
            ? "Payout সম্পন্ন হিসেবে recorded হলো; ব্যবহারকারী email/notification পাবেন।"
            : "Payout প্রত্যাখ্যাত হলো; ভাবনা ব্যবহারকারীর balance-এ ফেরত গেছে।",
      );
      if (detail?.id === payout.id) setDetail(null);
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : "কাজটি করা যায়নি।");
    } finally {
      setBusyID("");
    }
  };

  const showDetail = async (payout: Payout) => {
    setError("");
    try {
      const data = await apiRequest<{ payout: Payout }>(
        "GET",
        `/api/v1/admin/payouts/${payout.id}`,
      );
      setDetail(data.payout);
    } catch (e) {
      setError(e instanceof Error ? e.message : "বিস্তারিত লোড করা যায়নি।");
    }
  };

  return (
    <div>
      <PageTitle title="Payout অনুরোধ">
        <button className="btn btn-ghost" onClick={() => void load()}>
          Refresh
        </button>
      </PageTitle>
      <p className="muted intro">
        Admin-only: moderator-রা payout দেখতে/ছুঁতে পারেন না। প্রক্রিয়া:
        অনুমোদন → bKash/Nagad/Rocket/bank থেকে নিজে টাকা পাঠানো → TrxID দিয়ে
        সম্পন্ন। প্রত্যাখ্যান/বাতিলে ভাবনা balance-এ ফেরত যায়।
      </p>
      {error ? <Alert kind="error">{error}</Alert> : null}
      {notice ? <Alert kind="success">{notice}</Alert> : null}

      <div className="action-row" role="tablist" aria-label="Payout status">
        {PAYOUT_QUEUE_TABS.map((status) => (
          <button
            key={status}
            type="button"
            role="tab"
            aria-selected={tab === status}
            className={`btn ${tab === status ? "btn-primary" : "btn-ghost"}`}
            onClick={() => setTab(status)}
          >
            {label(PAYOUT_STATUS_LABELS, status)} ({formatCount(counts[status] ?? 0)})
          </button>
        ))}
      </div>

      {detail ? (
        <div className="card" style={{ padding: 16, marginTop: 14 }}>
          <strong>পাঠানোর তথ্য</strong>
          <p className="muted">
            {label(PAYOUT_METHOD_LABELS, detail.method_type)} · নম্বর/account:{" "}
            <strong>{detail.account_number ?? detail.masked_value}</strong> · নাম:{" "}
            {detail.account_name ?? "—"}
            {detail.bank_name ? ` · ${detail.bank_name}` : ""}
            {detail.branch_name ? ` (${detail.branch_name})` : ""}
            {detail.email ? ` · ${detail.email}` : ""}
          </p>
          <p className="muted">
            পরিমাণ: {formatVabna(detail.amount_vabna)} ={" "}
            {formatPoisha(detail.bdt_amount_poisha)} (locked rate: ১০০ ভাবনা ={" "}
            {formatPoisha(detail.locked_rate_poisha_per_100_vabna)})
          </p>
          <button className="btn btn-ghost" onClick={() => setDetail(null)}>
            বন্ধ করুন
          </button>
        </div>
      ) : null}

      {loading ? (
        <Loading />
      ) : payouts.length === 0 ? (
        <Empty text="এই অবস্থায় কোনো payout অনুরোধ নেই।" />
      ) : (
        <div className="card table-wrap" style={{ marginTop: 14 }}>
          <table className="table">
            <thead>
              <tr>
                <th>তারিখ</th>
                <th>ব্যবহারকারী</th>
                <th>মাধ্যম</th>
                <th>ভাবনা</th>
                <th>টাকা (locked)</th>
                <th>অবস্থা</th>
                <th>কাজ</th>
              </tr>
            </thead>
            <tbody>
              {payouts.map((payout) => (
                <tr key={payout.id}>
                  <td className="nowrap">{formatDateTime(payout.created_at)}</td>
                  <td>
                    {payout.display_name || payout.username || "—"}
                    {payout.username ? (
                      <span className="muted"> @{payout.username}</span>
                    ) : null}
                  </td>
                  <td>
                    {label(PAYOUT_METHOD_LABELS, payout.method_type)} ·{" "}
                    {payout.masked_value}
                    {payout.transaction_id ? (
                      <div className="muted">TrxID: {payout.transaction_id}</div>
                    ) : null}
                    {payout.rejection_reason ? (
                      <div className="muted">কারণ: {payout.rejection_reason}</div>
                    ) : null}
                  </td>
                  <td>{formatCount(payout.amount_vabna)}</td>
                  <td>{formatPoisha(payout.bdt_amount_poisha)}</td>
                  <td>
                    <Badge tone={statusTone(payout.status)}>
                      {label(PAYOUT_STATUS_LABELS, payout.status)}
                    </Badge>
                  </td>
                  <td>
                    <div className="action-row">
                      <button
                        className="btn btn-ghost"
                        disabled={busyID === payout.id}
                        onClick={() => void showDetail(payout)}
                      >
                        বিস্তারিত
                      </button>
                      {payout.status === "pending" ? (
                        <button
                          className="btn btn-primary"
                          disabled={busyID === payout.id}
                          onClick={() => void act(payout, "approve")}
                        >
                          অনুমোদন
                        </button>
                      ) : null}
                      {payout.status === "approved" ? (
                        <>
                          <input
                            className="input"
                            placeholder="TrxID / reference"
                            aria-label="Transaction ID"
                            value={references[payout.id] ?? ""}
                            onChange={(e) =>
                              setReferences((prev) => ({
                                ...prev,
                                [payout.id]: e.target.value,
                              }))
                            }
                          />
                          <button
                            className="btn btn-primary"
                            disabled={busyID === payout.id}
                            onClick={() => void act(payout, "complete")}
                          >
                            সম্পন্ন
                          </button>
                        </>
                      ) : null}
                      {payout.status === "pending" || payout.status === "approved" ? (
                        <>
                          <input
                            className="input"
                            placeholder="প্রত্যাখ্যানের কারণ"
                            aria-label="প্রত্যাখ্যানের কারণ"
                            value={reasons[payout.id] ?? ""}
                            onChange={(e) =>
                              setReasons((prev) => ({
                                ...prev,
                                [payout.id]: e.target.value,
                              }))
                            }
                          />
                          <button
                            className="btn btn-ghost"
                            disabled={busyID === payout.id}
                            onClick={() => void act(payout, "reject")}
                          >
                            প্রত্যাখ্যান
                          </button>
                        </>
                      ) : null}
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
}
