"use client";

// Payout section of /wallet (roadmap step 14): payout methods
// (masked list, add/delete), request form (amount, method, approx ৳
// at the current rate, minimum, available balance), and history with
// Bangla status labels. The rate locks at request time on the server.

import { useCallback, useEffect, useState } from "react";
import { apiRequest, formatCount, formatDate } from "@/lib/api";
import { NotificationsSkeleton } from "@/components/skeletons";
import {
  PAYOUT_METHOD_LABELS,
  PAYOUT_STATUS_LABELS,
  approxPoisha,
  formatPoisha,
  formatVabna,
  hasOpenPayout,
  isValidBdMobile,
  minPayoutFor,
  type PayoutMethod,
  type PayoutMethodType,
  type PayoutRequest,
  type WalletInfo,
} from "@/lib/wallet";

export function PayoutSection({
  wallet,
  onBalanceChanged,
}: {
  wallet: WalletInfo;
  onBalanceChanged: () => void;
}) {
  const [methods, setMethods] = useState<PayoutMethod[]>([]);
  const [payouts, setPayouts] = useState<PayoutRequest[]>([]);
  const [loaded, setLoaded] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);

  // Add-method form
  const [methodType, setMethodType] = useState<PayoutMethodType>("bkash");
  const [accountNumber, setAccountNumber] = useState("");
  const [accountName, setAccountName] = useState("");
  const [bankName, setBankName] = useState("");
  const [branchName, setBranchName] = useState("");

  // Request form
  const [requestMethodID, setRequestMethodID] = useState("");
  const [amount, setAmount] = useState("");

  const load = useCallback(async () => {
    try {
      const [m, p] = await Promise.all([
        apiRequest<{ payout_methods: PayoutMethod[] }>(
          "GET",
          "/api/v1/me/payout-methods",
        ),
        apiRequest<{ payouts: PayoutRequest[] }>(
          "GET",
          "/api/v1/me/payouts?limit=20",
        ),
      ]);
      setMethods(m.payout_methods ?? []);
      setPayouts(p.payouts ?? []);
      setLoaded(true);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Payout তথ্য লোড করা যায়নি।");
      setLoaded(true);
    }
  }, []);

  useEffect(() => {
    let alive = true;
    (async () => {
      try {
        const [m, p] = await Promise.all([
          apiRequest<{ payout_methods: PayoutMethod[] }>(
            "GET",
            "/api/v1/me/payout-methods",
          ),
          apiRequest<{ payouts: PayoutRequest[] }>(
            "GET",
            "/api/v1/me/payouts?limit=20",
          ),
        ]);
        if (!alive) return;
        setMethods(m.payout_methods ?? []);
        setPayouts(p.payouts ?? []);
        setLoaded(true);
      } catch (e) {
        if (!alive) return;
        setError(e instanceof Error ? e.message : "Payout তথ্য লোড করা যায়নি।");
        setLoaded(true);
      }
    })();
    return () => {
      alive = false;
    };
  }, []);

  const selectedMethod =
    methods.find((m) => m.id === requestMethodID) ?? methods[0];
  const amountVabna = Number(amount);
  const amountValid = Number.isInteger(amountVabna) && amountVabna > 0;
  const minimum = selectedMethod
    ? minPayoutFor(wallet, selectedMethod.method_type)
    : wallet.min_payout_mobile_vabna;
  const open = hasOpenPayout(payouts);

  const addMethod = async () => {
    setError("");
    setNotice("");
    if (methodType !== "bank" && !isValidBdMobile(accountNumber)) {
      setError("সঠিক Bangladeshi mobile নম্বর দিন (01 দিয়ে শুরু, ১১ সংখ্যা)।");
      return;
    }
    if (accountName.trim().length < 2) {
      setError("Account-এর নাম দিন।");
      return;
    }
    if (methodType === "bank" && (!bankName.trim() || !branchName.trim())) {
      setError("Bank ও branch-এর নাম দিন।");
      return;
    }
    setBusy(true);
    try {
      await apiRequest("POST", "/api/v1/me/payout-methods", {
        method_type: methodType,
        account_number: accountNumber.trim(),
        account_name: accountName.trim(),
        bank_name: methodType === "bank" ? bankName.trim() : "",
        branch_name: methodType === "bank" ? branchName.trim() : "",
      });
      setAccountNumber("");
      setAccountName("");
      setBankName("");
      setBranchName("");
      setNotice("Payout মাধ্যম যোগ হয়েছে।");
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : "মাধ্যম যোগ করা যায়নি।");
    } finally {
      setBusy(false);
    }
  };

  const deleteMethod = async (method: PayoutMethod) => {
    if (!window.confirm("এই payout মাধ্যমটি মুছে ফেলবেন?")) return;
    setError("");
    setNotice("");
    setBusy(true);
    try {
      await apiRequest("DELETE", `/api/v1/me/payout-methods/${method.id}`);
      setNotice("Payout মাধ্যম মুছে ফেলা হয়েছে।");
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : "মুছতে পারা যায়নি।");
    } finally {
      setBusy(false);
    }
  };

  const requestPayout = async () => {
    setError("");
    setNotice("");
    if (!selectedMethod) {
      setError("আগে একটি payout মাধ্যম যোগ করুন।");
      return;
    }
    if (!amountValid) {
      setError("ভাবনার পরিমাণ পূর্ণ সংখ্যায় দিন।");
      return;
    }
    if (amountVabna < minimum) {
      setError(
        `এই মাধ্যমে কমপক্ষে ${formatVabna(minimum)} তুলতে হবে।`,
      );
      return;
    }
    if (amountVabna > wallet.balance_vabna) {
      setError("Withdrawable balance-এর চেয়ে বেশি তোলা যাবে না।");
      return;
    }
    setBusy(true);
    try {
      await apiRequest("POST", "/api/v1/me/payouts", {
        method_id: selectedMethod.id,
        amount_vabna: amountVabna,
      });
      setAmount("");
      setNotice(
        "Payout অনুরোধ গৃহীত হয়েছে। ভাবনা balance থেকে কেটে রাখা হয়েছে; অনুমোদনের পর টাকা পাঠানো হবে।",
      );
      await load();
      onBalanceChanged();
    } catch (e) {
      setError(e instanceof Error ? e.message : "অনুরোধ করা যায়নি।");
    } finally {
      setBusy(false);
    }
  };

  const cancelPayout = async (payout: PayoutRequest) => {
    if (!window.confirm("Payout অনুরোধটি বাতিল করবেন? ভাবনা balance-এ ফেরত আসবে।")) return;
    setError("");
    setNotice("");
    setBusy(true);
    try {
      await apiRequest("POST", `/api/v1/me/payouts/${payout.id}/cancel`, {});
      setNotice("Payout অনুরোধ বাতিল হয়েছে; ভাবনা balance-এ ফেরত এসেছে।");
      await load();
      onBalanceChanged();
    } catch (e) {
      setError(e instanceof Error ? e.message : "বাতিল করা যায়নি।");
    } finally {
      setBusy(false);
    }
  };

  if (!loaded) {
    return (
      <section className="wallet-section">
        <h2 className="comments-title">Payout</h2>
        <NotificationsSkeleton />
      </section>
    );
  }

  return (
    <section className="wallet-section">
      <h2 className="comments-title">Payout</h2>
      {error ? (
        <div className="form-error" role="alert">
          {error}{" "}
          <button
            type="button"
            className="report-link"
            disabled={busy}
            onClick={() => void load()}
          >
            আবার চেষ্টা করুন
          </button>
        </div>
      ) : null}
      {notice ? (
        <div className="form-success" role="status">
          {notice}
        </div>
      ) : null}

      <h3 className="wallet-subtitle">Payout মাধ্যম</h3>
      {methods.length === 0 ? (
        <p className="eng-note">
          এখনো কোনো payout মাধ্যম যোগ করেননি। bKash/Nagad/Rocket নম্বর বা
          bank account যোগ করুন।
        </p>
      ) : (
        <div className="notification-list">
          {methods.map((method) => (
            <div className="notification wallet-ledger-row" key={method.id}>
              <div>
                <strong>
                  {PAYOUT_METHOD_LABELS[method.method_type] ?? method.method_type}{" "}
                  · {method.masked_value}
                </strong>
                <div className="meta-sub">
                  {method.account_name}
                  {method.bank_name ? ` · ${method.bank_name}` : ""}
                </div>
              </div>
              <button
                type="button"
                className="like-btn"
                disabled={busy || open}
                title={
                  open
                    ? "চলমান payout অনুরোধ থাকলে মাধ্যম মোছা যাবে না"
                    : undefined
                }
                onClick={() => void deleteMethod(method)}
              >
                মুছুন
              </button>
            </div>
          ))}
        </div>
      )}

      <div className="wallet-form">
        <div className="form-field">
          <label htmlFor="payout-method-type">মাধ্যম</label>
          <select
            id="payout-method-type"
            value={methodType}
            onChange={(e) => setMethodType(e.target.value as PayoutMethodType)}
          >
            <option value="bkash">bKash</option>
            <option value="nagad">Nagad</option>
            <option value="rocket">Rocket</option>
            <option value="bank">Bank</option>
          </select>
        </div>
        <div className="form-field">
          <label htmlFor="payout-account-number">
            {methodType === "bank" ? "Bank account নম্বর" : "Mobile নম্বর"}
          </label>
          <input
            id="payout-account-number"
            inputMode={methodType === "bank" ? "text" : "numeric"}
            autoComplete="off"
            value={accountNumber}
            onChange={(e) => setAccountNumber(e.target.value)}
            placeholder={methodType === "bank" ? "" : "01XXXXXXXXX"}
          />
        </div>
        <div className="form-field">
          <label htmlFor="payout-account-name">Account-এর নাম</label>
          <input
            id="payout-account-name"
            autoComplete="off"
            value={accountName}
            onChange={(e) => setAccountName(e.target.value)}
          />
        </div>
        {methodType === "bank" ? (
          <>
            <div className="form-field">
              <label htmlFor="payout-bank-name">Bank-এর নাম</label>
              <input
                id="payout-bank-name"
                autoComplete="off"
                value={bankName}
                onChange={(e) => setBankName(e.target.value)}
              />
            </div>
            <div className="form-field">
              <label htmlFor="payout-branch-name">Branch-এর নাম</label>
              <input
                id="payout-branch-name"
                autoComplete="off"
                value={branchName}
                onChange={(e) => setBranchName(e.target.value)}
              />
            </div>
          </>
        ) : null}
        <button
          type="button"
          className="like-btn"
          disabled={busy}
          onClick={() => void addMethod()}
        >
          মাধ্যম যোগ করুন
        </button>
      </div>

      <h3 className="wallet-subtitle">Payout অনুরোধ</h3>
      {open ? (
        <p className="eng-note">
          আপনার একটি payout অনুরোধ চলমান আছে। সেটি সম্পন্ন/প্রত্যাখ্যাত/বাতিল
          হলে আবার অনুরোধ করতে পারবেন।
        </p>
      ) : (
        <div className="wallet-form">
          <p className="eng-note">
            Withdrawable balance: {formatVabna(wallet.balance_vabna)} (আনুমানিক{" "}
            {formatPoisha(wallet.approx_balance_poisha)}) · কমপক্ষে{" "}
            {formatVabna(minimum)} (
            {selectedMethod
              ? (PAYOUT_METHOD_LABELS[selectedMethod.method_type] ??
                selectedMethod.method_type)
              : "mobile"}
            )
          </p>
          <div className="form-field">
            <label htmlFor="payout-request-method">কোথায় পাঠাবো?</label>
            <select
              id="payout-request-method"
              value={selectedMethod?.id ?? ""}
              onChange={(e) => setRequestMethodID(e.target.value)}
            >
              {methods.length === 0 ? (
                <option value="">আগে মাধ্যম যোগ করুন</option>
              ) : null}
              {methods.map((method) => (
                <option key={method.id} value={method.id}>
                  {PAYOUT_METHOD_LABELS[method.method_type] ?? method.method_type}{" "}
                  · {method.masked_value}
                </option>
              ))}
            </select>
          </div>
          <div className="form-field">
            <label htmlFor="payout-amount">পরিমাণ (ভাবনা)</label>
            <input
              id="payout-amount"
              inputMode="numeric"
              autoComplete="off"
              value={amount}
              onChange={(e) => setAmount(e.target.value.replace(/[^\d]/g, ""))}
              placeholder={String(minimum)}
            />
          </div>
          {amountValid ? (
            <p className="eng-note">
              {formatVabna(amountVabna)} ≈{" "}
              {formatPoisha(
                approxPoisha(amountVabna, wallet.rate.bdt_poisha_per_100_vabna),
              )}{" "}
              (বর্তমান rate-এ; অনুরোধের সময় rate lock হয়ে যাবে)
            </p>
          ) : null}
          <button
            type="button"
            className="primary-btn"
            disabled={busy || methods.length === 0}
            onClick={() => void requestPayout()}
          >
            Payout অনুরোধ করুন
          </button>
        </div>
      )}

      <h3 className="wallet-subtitle">Payout ইতিহাস</h3>
      {payouts.length === 0 ? (
        <p className="eng-note">এখনো কোনো payout অনুরোধ করেননি।</p>
      ) : (
        <div className="wallet-table-wrap">
          <table className="block-table wallet-table">
            <thead>
              <tr>
                <th>তারিখ</th>
                <th>মাধ্যম</th>
                <th>ভাবনা</th>
                <th>টাকা</th>
                <th>অবস্থা</th>
                <th></th>
              </tr>
            </thead>
            <tbody>
              {payouts.map((payout) => (
                <tr key={payout.id}>
                  <td>{formatDate(payout.created_at)}</td>
                  <td>
                    {PAYOUT_METHOD_LABELS[payout.method_type] ??
                      payout.method_type}{" "}
                    · {payout.masked_value}
                    {payout.transaction_id
                      ? ` · TrxID: ${payout.transaction_id}`
                      : ""}
                    {payout.rejection_reason
                      ? ` · কারণ: ${payout.rejection_reason}`
                      : ""}
                  </td>
                  <td>{formatCount(payout.amount_vabna)}</td>
                  <td>{formatPoisha(payout.bdt_amount_poisha)}</td>
                  <td>
                    {PAYOUT_STATUS_LABELS[payout.status] ?? payout.status}
                  </td>
                  <td>
                    {payout.status === "pending" ? (
                      <button
                        type="button"
                        className="like-btn"
                        disabled={busy}
                        onClick={() => void cancelPayout(payout)}
                      >
                        বাতিল করুন
                      </button>
                    ) : null}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}
