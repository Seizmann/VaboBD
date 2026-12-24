"use client";

// /wallet (roadmap steps 13-14): balance, hold, lifetime, rate, payout
// progress + payout section, ledger, and daily earning. Login-required; non-Trainers see
// how earning works instead of empty numbers only.

import { useCallback, useEffect, useState } from "react";
import Link from "next/link";
import { ApiError, apiRequest, formatCount, formatDate } from "@/lib/api";
import { PayoutSection } from "@/components/payout-section";
import { WalletSkeleton } from "@/components/skeletons";
import {
  EARNING_STATUS_LABELS,
  LEDGER_LABELS,
  formatPoisha,
  formatRate,
  formatVabna,
  payoutProgress,
  type EarningRow,
  type EarningTotals,
  type LedgerEntry,
  type WalletInfo,
} from "@/lib/wallet";

type State =
  | { kind: "loading" }
  | { kind: "guest" }
  | { kind: "error"; message: string }
  | {
      kind: "ready";
      wallet: WalletInfo;
      ledger: LedgerEntry[];
      nextCursor: string;
      earning: EarningRow[];
      totals: EarningTotals;
    };

export function WalletPage() {
  const [state, setState] = useState<State>({ kind: "loading" });
  const [loadingMore, setLoadingMore] = useState(false);
  const [moreError, setMoreError] = useState(false);

  const [reloadKey, setReloadKey] = useState(0);
  const reload = useCallback(() => setReloadKey((k) => k + 1), []);

  useEffect(() => {
    let alive = true;
    (async () => {
      try {
        const [wallet, ledger, earning] = await Promise.all([
          apiRequest<WalletInfo>("GET", "/api/v1/me/wallet"),
          apiRequest<{ entries: LedgerEntry[]; next_cursor: string }>(
            "GET",
            "/api/v1/me/wallet/ledger?limit=20",
          ),
          apiRequest<{ earning: EarningRow[]; totals: EarningTotals }>(
            "GET",
            "/api/v1/me/earning?limit=30",
          ),
        ]);
        if (!alive) return;
        setState({
          kind: "ready",
          wallet,
          ledger: ledger.entries ?? [],
          nextCursor: ledger.next_cursor ?? "",
          earning: earning.earning ?? [],
          totals: earning.totals,
        });
      } catch (e) {
        if (!alive) return;
        if (e instanceof ApiError && e.code === "unauthorized") {
          setState({ kind: "guest" });
        } else {
          setState({
            kind: "error",
            message: e instanceof Error ? e.message : "লোড করা যায়নি।",
          });
        }
      }
    })();
    return () => {
      alive = false;
    };
  }, [reloadKey]);

  if (state.kind === "loading") {
    return <WalletSkeleton />;
  }
  if (state.kind === "guest") {
    return (
      <div className="notification">
        <p>ভাবনা wallet দেখতে আগে login করুন।</p>
        <p className="eng-note">
          <Link href="/login">Login করুন</Link>
        </p>
      </div>
    );
  }
  if (state.kind === "error") {
    return (
      <div className="form-error" role="alert">
        {state.message}{" "}
        <button type="button" className="report-link" onClick={reload}>
          আবার চেষ্টা করুন
        </button>
      </div>
    );
  }

  const { wallet, ledger, earning, totals } = state;
  const mobileProgress = payoutProgress(
    wallet.balance_vabna,
    wallet.min_payout_mobile_vabna,
  );
  const bankProgress = payoutProgress(
    wallet.balance_vabna,
    wallet.min_payout_bank_vabna,
  );

  const loadMore = async () => {
    if (state.kind !== "ready" || !state.nextCursor || loadingMore) return;
    setLoadingMore(true);
    setMoreError(false);
    try {
      const page = await apiRequest<{
        entries: LedgerEntry[];
        next_cursor: string;
      }>(
        "GET",
        `/api/v1/me/wallet/ledger?limit=20&cursor=${encodeURIComponent(state.nextCursor)}`,
      );
      setState((prev) =>
        prev.kind === "ready"
          ? {
              ...prev,
              ledger: [...prev.ledger, ...(page.entries ?? [])],
              nextCursor: page.next_cursor ?? "",
            }
          : prev,
      );
    } catch {
      // Keep what is on screen; say so instead of failing silently.
      setMoreError(true);
    } finally {
      setLoadingMore(false);
    }
  };

  return (
    <div>
      {!wallet.is_trainer ? (
        <div className="notification wallet-cta">
          <p>
            <strong>আপনি এখনো Trainer নন।</strong> Trainer-দের প্রকাশিত
            পোস্টে valid view (কমপক্ষে {formatCount(wallet.valid_view_seconds)}{" "}
            সেকেন্ড পড়া + scroll) থেকে ভাবনা আয় হয় — প্রতি{" "}
            {formatCount(1000)} valid view-এ{" "}
            {formatVabna(wallet.vabna_per_1000_views)}।
          </p>
          <p className="eng-note">
            নিয়মিত ভালো পোস্ট লিখুন, Trainer badge পেলে আয় শুরু হবে।{" "}
            <Link href="/write">পোস্ট লিখুন</Link>
          </p>
        </div>
      ) : null}

      <div className="wallet-cards">
        <div className="wallet-card">
          <span>Withdrawable balance</span>
          <b>{formatVabna(wallet.balance_vabna)}</b>
          <small>আনুমানিক {formatPoisha(wallet.approx_balance_poisha)}</small>
        </div>
        <div className="wallet-card">
          <span>Hold-এ আছে ({formatCount(wallet.hold_days)} দিন)</span>
          <b>{formatVabna(wallet.pending_vabna)}</b>
          <small>আনুমানিক {formatPoisha(wallet.approx_pending_poisha)}</small>
        </div>
        <div className="wallet-card">
          <span>সর্বমোট আয়</span>
          <b>{formatVabna(wallet.lifetime_earned_vabna)}</b>
          <small>
            তোলা হয়েছে {formatVabna(wallet.lifetime_withdrawn_vabna)}
          </small>
        </div>
        <div className="wallet-card">
          <span>বর্তমান rate</span>
          <b>{formatRate(wallet.rate.bdt_poisha_per_100_vabna)}</b>
          <small>
            প্রতি {formatCount(1000)} valid view ={" "}
            {formatVabna(wallet.vabna_per_1000_views)}
          </small>
        </div>
      </div>

      <section className="wallet-section">
        <h2 className="comments-title">Payout-এর দিকে অগ্রগতি</h2>
        <p className="eng-note">
          bKash/Nagad/Rocket: কমপক্ষে {formatVabna(wallet.min_payout_mobile_vabna)}{" "}
          ({formatCount(mobileProgress)}%) · Bank: কমপক্ষে{" "}
          {formatVabna(wallet.min_payout_bank_vabna)} ({formatCount(bankProgress)}%)
        </p>
        <div
          className="wallet-progress"
          role="progressbar"
          aria-valuenow={mobileProgress}
          aria-valuemin={0}
          aria-valuemax={100}
          aria-label="Mobile payout progress"
        >
          <div style={{ width: `${mobileProgress}%` }} />
        </div>
      </section>

      <PayoutSection wallet={wallet} onBalanceChanged={reload} />

      <section className="wallet-section">
        <h2 className="comments-title">দৈনিক আয়</h2>
        <p className="eng-note">
          সর্বমোট valid view {formatCount(totals.valid_views)} · Hold-এ{" "}
          {formatVabna(totals.pending_vabna)} · অনুমোদিত{" "}
          {formatVabna(totals.approved_vabna)}
          {totals.reversed_vabna > 0
            ? ` · বাতিল ${formatVabna(totals.reversed_vabna)}`
            : ""}
        </p>
        {earning.length === 0 ? (
          <p className="eng-note">এখনো কোনো দৈনিক আয় recorded হয়নি।</p>
        ) : (
          <div className="wallet-table-wrap">
            <table className="block-table wallet-table">
              <thead>
                <tr>
                  <th>তারিখ</th>
                  <th>পোস্ট</th>
                  <th>Valid view</th>
                  <th>আয়</th>
                  <th>অবস্থা</th>
                </tr>
              </thead>
              <tbody>
                {earning.map((row) => (
                  <tr key={row.id}>
                    <td>{formatDate(row.day)}</td>
                    <td>
                      <Link href={`/post/${row.post_slug}`}>{row.post_title}</Link>
                    </td>
                    <td>{formatCount(row.valid_views)}</td>
                    <td>{formatVabna(row.amount_vabna)}</td>
                    <td>{EARNING_STATUS_LABELS[row.status] ?? row.status}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>

      <section className="wallet-section">
        <h2 className="comments-title">Ledger</h2>
        {ledger.length === 0 ? (
          <p className="eng-note">এখনো কোনো ledger entry নেই।</p>
        ) : (
          <div className="notification-list">
            {ledger.map((entry) => (
              <div className="notification wallet-ledger-row" key={entry.id}>
                <div>
                  <strong>{LEDGER_LABELS[entry.entry_type] ?? entry.entry_type}</strong>
                  <div className="meta-sub">
                    {formatDate(entry.created_at)} ·{" "}
                    {entry.bucket === "pending" ? "Hold" : "Balance"}
                    {entry.note ? ` · ${entry.note}` : ""}
                  </div>
                </div>
                <b className={entry.amount_vabna >= 0 ? "wallet-plus" : "wallet-minus"}>
                  {entry.amount_vabna >= 0 ? "+" : ""}
                  {formatVabna(entry.amount_vabna)}
                </b>
              </div>
            ))}
          </div>
        )}
        {moreError ? (
          <p className="form-error" role="alert" style={{ marginTop: 14 }}>
            আরও ledger entry আনা যায়নি। আবার চেষ্টা করুন।
          </p>
        ) : null}
        {state.nextCursor ? (
          <button
            type="button"
            className="like-btn"
            style={{ marginTop: 14 }}
            disabled={loadingMore}
            onClick={() => void loadMore()}
          >
            {loadingMore ? "লোড হচ্ছে…" : "আরও দেখুন"}
          </button>
        ) : null}
      </section>
    </div>
  );
}
