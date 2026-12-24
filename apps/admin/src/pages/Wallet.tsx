import { useCallback, useEffect, useState } from "react";
import { apiRequest, listFrom } from "../lib/api";
import {
  LEDGER_LABELS,
  formatCount,
  formatDateTime,
  formatPoisha,
  formatRate,
  formatVabna,
  label,
} from "../lib/helpers";
import { Alert, Empty, Loading, PageTitle } from "../components/ui";

interface Overview {
  totals: Record<string, number>;
  rate: { bdt_poisha_per_100_vabna: number; effective_at: string };
  settings: Record<string, number>;
  top_earners: TopEarner[];
  recent_ledger: RecentLedger[];
}
interface TopEarner {
  user_id: string;
  username: string;
  display_name: string;
  balance_vabna: number;
  pending_vabna: number;
  lifetime_earned_vabna: number;
}
interface RecentLedger {
  id: string;
  username: string;
  bucket: string;
  entry_type: string;
  amount_vabna: number;
  note: string;
  created_at: string;
}
interface ExchangeRate {
  id: string;
  bdt_poisha_per_100_vabna: number;
  effective_at: string;
  created_by_username: string | null;
  reason: string;
}

// Wallet overview + exchange rate (step 13). Moderators read-only;
// rate change is admin-only and forward-only (new append-only row).
export default function Wallet({ isAdmin }: { isAdmin: boolean }) {
  const [overview, setOverview] = useState<Overview | null>(null);
  const [history, setHistory] = useState<ExchangeRate[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [rateInput, setRateInput] = useState("");
  const [reason, setReason] = useState("");
  const [busy, setBusy] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const [o, h] = await Promise.all([
        apiRequest<Overview>("GET", "/api/v1/admin/wallet/overview"),
        apiRequest<unknown>("GET", "/api/v1/admin/wallet/exchange-rates"),
      ]);
      setOverview(o);
      setHistory(listFrom<ExchangeRate>(h, "exchange_rates"));
      setError("");
    } catch (e) {
      setError(e instanceof Error ? e.message : "লোড করা যায়নি।");
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const changeRate = async () => {
    const poisha = Number(rateInput.trim());
    if (!Number.isInteger(poisha) || poisha <= 0) {
      setError("Rate poisha-তে পূর্ণ সংখ্যা হতে হবে (১০০ ভাবনা = কত poisha)।");
      return;
    }
    if (!reason.trim()) {
      setError("কারণ লেখা বাধ্যতামূলক।");
      return;
    }
    setBusy(true);
    setNotice("");
    try {
      await apiRequest("POST", "/api/v1/admin/wallet/exchange-rate", {
        bdt_poisha_per_100_vabna: poisha,
        reason: reason.trim(),
      });
      setRateInput("");
      setReason("");
      setNotice(
        `নতুন rate চালু হলো: ${formatRate(poisha)}। আগের আয় বদলাবে না — rate শুধু সামনে থেকে প্রযোজ্য।`,
      );
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Rate বদলানো যায়নি।");
    } finally {
      setBusy(false);
    }
  };

  const totals = overview?.totals ?? {};
  const cards: { label: string; value: string }[] = overview
    ? [
        { label: "মোট wallet", value: formatCount(totals.wallets ?? 0) },
        { label: "Withdrawable balance", value: formatVabna(totals.balance_vabna ?? 0) },
        { label: "Hold-এ (pending)", value: formatVabna(totals.pending_vabna ?? 0) },
        { label: "সর্বমোট আয়", value: formatVabna(totals.lifetime_earned_vabna ?? 0) },
        { label: "সর্বমোট তোলা", value: formatVabna(totals.lifetime_withdrawn_vabna ?? 0) },
        {
          label: "Hold-এ থাকা দৈনিক আয়",
          value: `${formatVabna(totals.earning_pending_vabna ?? 0)} (${formatCount(totals.earning_pending_count ?? 0)} দিন)`,
        },
        { label: "অনুমোদিত আয়", value: formatVabna(totals.earning_approved_vabna ?? 0) },
        { label: "বাতিল আয়", value: formatVabna(totals.earning_reversed_vabna ?? 0) },
        { label: "সর্বমোট valid view", value: formatCount(totals.valid_views_total ?? 0) },
        {
          label: "বর্তমান rate",
          value: formatRate(overview.rate.bdt_poisha_per_100_vabna),
        },
      ]
    : [];

  return (
    <section>
      <PageTitle title="ভাবনা wallet">
        <button className="btn btn-ghost" onClick={() => void load()}>
          Refresh
        </button>
      </PageTitle>
      {error ? <Alert kind="error">{error}</Alert> : null}
      {notice ? <Alert kind="success">{notice}</Alert> : null}
      {loading ? (
        <Loading />
      ) : !overview ? (
        <Empty text="Wallet তথ্য পাওয়া যায়নি।" />
      ) : (
        <>
          <div className="stat-grid">
            {cards.map((card) => (
              <div className="stat-card" key={card.label}>
                <div className="stat-value">{card.value}</div>
                <div className="stat-label">{card.label}</div>
              </div>
            ))}
          </div>
          <p className="muted intro" style={{ marginTop: 14 }}>
            প্রতি {formatCount(1000)} valid view ={" "}
            {formatVabna(overview.settings.vabna_per_1000_views ?? 50)} · Hold{" "}
            {formatCount(overview.settings.hold_days ?? 30)} দিন · Valid view{" "}
            {formatCount(overview.settings.valid_view_seconds ?? 30)} সেকেন্ড +
            scroll · Payout কমপক্ষে mobile{" "}
            {formatVabna(overview.settings.min_payout_mobile_vabna ?? 5000)},
            bank {formatVabna(overview.settings.min_payout_bank_vabna ?? 10000)}
          </p>

          <h2 className="section-title">সেরা উপার্জনকারী</h2>
          {overview.top_earners.length === 0 ? (
            <Empty text="এখনো কোনো wallet নেই।" />
          ) : (
            <div className="card table-wrap">
              <table className="table">
                <thead>
                  <tr>
                    <th>ব্যবহারকারী</th>
                    <th>Balance</th>
                    <th>Hold-এ</th>
                    <th>সর্বমোট আয়</th>
                  </tr>
                </thead>
                <tbody>
                  {overview.top_earners.map((u) => (
                    <tr key={u.user_id}>
                      <td>
                        {u.display_name || u.username}{" "}
                        <span className="muted">@{u.username}</span>
                      </td>
                      <td>{formatVabna(u.balance_vabna)}</td>
                      <td>{formatVabna(u.pending_vabna)}</td>
                      <td>{formatVabna(u.lifetime_earned_vabna)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}

          <h2 className="section-title">Exchange rate</h2>
          <p className="muted">
            বর্তমান: <strong>{formatRate(overview.rate.bdt_poisha_per_100_vabna)}</strong>{" "}
            ({formatPoisha(overview.rate.bdt_poisha_per_100_vabna)} প্রতি ১০০
            ভাবনা), কার্যকর {formatDateTime(overview.rate.effective_at)} থেকে।
            Rate বদলালে শুধু সামনে থেকে প্রযোজ্য হবে; আগের আয় বা ledger
            বদলাবে না।
          </p>
          {isAdmin ? (
            <div className="action-row">
              <input
                className="input"
                inputMode="numeric"
                placeholder="নতুন rate (poisha / ১০০ ভাবনা, যেমন 1000)"
                value={rateInput}
                onChange={(e) => setRateInput(e.target.value)}
              />
              <input
                className="input"
                placeholder="কারণ (বাধ্যতামূলক)"
                value={reason}
                onChange={(e) => setReason(e.target.value)}
              />
              <button
                className="btn btn-primary"
                disabled={busy || !rateInput.trim() || !reason.trim()}
                onClick={() => void changeRate()}
              >
                Rate বদলান
              </button>
            </div>
          ) : (
            <p className="muted">Moderator হিসেবে rate বদলানো যায় না — শুধু দেখা যায়।</p>
          )}
          {history.length === 0 ? (
            <Empty text="Rate history নেই।" />
          ) : (
            <div className="card table-wrap">
              <table className="table">
                <thead>
                  <tr>
                    <th>Rate</th>
                    <th>কার্যকর</th>
                    <th>কে বদলেছেন</th>
                    <th>কারণ</th>
                  </tr>
                </thead>
                <tbody>
                  {history.map((r) => (
                    <tr key={r.id}>
                      <td>{formatRate(r.bdt_poisha_per_100_vabna)}</td>
                      <td>{formatDateTime(r.effective_at)}</td>
                      <td>{r.created_by_username ?? "—"}</td>
                      <td>{r.reason}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}

          <h2 className="section-title">সাম্প্রতিক ledger</h2>
          {overview.recent_ledger.length === 0 ? (
            <Empty text="এখনো কোনো ledger entry নেই।" />
          ) : (
            <div className="card table-wrap">
              <table className="table">
                <thead>
                  <tr>
                    <th>সময়</th>
                    <th>ব্যবহারকারী</th>
                    <th>ধরন</th>
                    <th>Bucket</th>
                    <th>পরিমাণ</th>
                    <th>Note</th>
                  </tr>
                </thead>
                <tbody>
                  {overview.recent_ledger.map((e) => (
                    <tr key={e.id}>
                      <td className="nowrap">{formatDateTime(e.created_at)}</td>
                      <td>@{e.username}</td>
                      <td>{label(LEDGER_LABELS, e.entry_type)}</td>
                      <td>{e.bucket === "pending" ? "Hold" : "Balance"}</td>
                      <td className="nowrap">
                        {e.amount_vabna >= 0 ? "+" : ""}
                        {formatVabna(e.amount_vabna)}
                      </td>
                      <td>{e.note}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </>
      )}
    </section>
  );
}
