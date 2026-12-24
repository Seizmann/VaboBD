// Wallet/Vabna types + formatting (roadmap step 13, REQUIREMENT §9).
// Money is integer Vabna / poisha end to end; formatting only happens
// here, at display time.

export interface WalletInfo {
  balance_vabna: number;
  pending_vabna: number;
  lifetime_earned_vabna: number;
  lifetime_withdrawn_vabna: number;
  is_trainer: boolean;
  rate: { bdt_poisha_per_100_vabna: number; effective_at: string };
  approx_balance_poisha: number;
  approx_pending_poisha: number;
  min_payout_mobile_vabna: number;
  min_payout_bank_vabna: number;
  vabna_per_1000_views: number;
  hold_days: number;
  valid_view_seconds: number;
}

export interface LedgerEntry {
  id: string;
  bucket: "pending" | "balance";
  entry_type: string;
  amount_vabna: number;
  note: string;
  earning_daily_id: string | null;
  created_at: string;
}

export interface EarningRow {
  id: string;
  post_id: string;
  post_title: string;
  post_slug: string;
  day: string;
  valid_views: number;
  rate_vabna_per_1000_views: number;
  amount_vabna: number;
  status: "pending" | "approved" | "reversed";
  remainder_out: number;
  approved_at: string | null;
}

export interface EarningTotals {
  valid_views: number;
  pending_vabna: number;
  approved_vabna: number;
  reversed_vabna: number;
}

const bnNumber = new Intl.NumberFormat("bn-BD");

/** "৫,০০০ ভাবনা" — signed values keep their sign. */
export function formatVabna(vabna: number): string {
  return `${bnNumber.format(vabna)} ভাবনা`;
}

/** Poisha -> "৳৫০০" / "৳১০.৫০" (paisa shown only when non-zero). */
export function formatPoisha(poisha: number): string {
  const sign = poisha < 0 ? "-" : "";
  const abs = Math.abs(Math.trunc(poisha));
  const taka = Math.floor(abs / 100);
  const paisa = abs % 100;
  if (paisa === 0) return `${sign}৳${bnNumber.format(taka)}`;
  const paisaText = bnNumber.format(paisa).padStart(2, "০");
  return `${sign}৳${bnNumber.format(taka)}.${paisaText}`;
}

/** Rate line: 1000 poisha/100 Vabna -> "১০০ ভাবনা = ৳১০". */
export function formatRate(poishaPer100Vabna: number): string {
  return `${bnNumber.format(100)} ভাবনা = ${formatPoisha(poishaPer100Vabna)}`;
}

/** Integer floor conversion, same formula as the backend. */
export function approxPoisha(vabna: number, poishaPer100Vabna: number): number {
  if (vabna <= 0 || poishaPer100Vabna <= 0) return 0;
  return Math.floor((vabna * poishaPer100Vabna) / 100);
}

/** 0–100 progress of balance toward a payout minimum. */
export function payoutProgress(balanceVabna: number, minVabna: number): number {
  if (minVabna <= 0) return 100;
  if (balanceVabna <= 0) return 0;
  return Math.min(100, Math.floor((balanceVabna * 100) / minVabna));
}

export const LEDGER_LABELS: Record<string, string> = {
  earning: "আয় (hold-এ)",
  earning_reversal: "আয় বাতিল",
  hold_release: "Hold থেকে মুক্তি",
  payout_debit: "Payout",
  payout_refund: "Payout ফেরত",
  adjustment: "সমন্বয়",
  adjustment_reversal: "সমন্বয় বাতিল",
};

export const EARNING_STATUS_LABELS: Record<string, string> = {
  pending: "Hold-এ আছে",
  approved: "অনুমোদিত",
  reversed: "বাতিল",
};

// --- Payouts (step 14) ---

export type PayoutMethodType = "bkash" | "nagad" | "rocket" | "bank";

export interface PayoutMethod {
  id: string;
  method_type: PayoutMethodType;
  masked_value: string;
  account_name: string;
  bank_name?: string;
  account_number?: string; // own detail only; lists are masked
  branch_name?: string;
  created_at: string;
  updated_at: string;
}

export type PayoutStatus =
  | "pending"
  | "approved"
  | "paid"
  | "rejected"
  | "cancelled";

export interface PayoutRequest {
  id: string;
  method_id: string;
  method_type: PayoutMethodType;
  masked_value: string;
  amount_vabna: number;
  locked_rate_poisha_per_100_vabna: number;
  bdt_amount_poisha: number;
  status: PayoutStatus;
  transaction_id: string | null;
  rejection_reason: string | null;
  created_at: string;
  approved_at: string | null;
  paid_at: string | null;
  rejected_at: string | null;
  cancelled_at: string | null;
}

export const PAYOUT_METHOD_LABELS: Record<string, string> = {
  bkash: "bKash",
  nagad: "Nagad",
  rocket: "Rocket",
  bank: "Bank",
};

export const PAYOUT_STATUS_LABELS: Record<string, string> = {
  pending: "অপেক্ষমাণ",
  approved: "অনুমোদিত — পাঠানো হচ্ছে",
  paid: "সম্পন্ন",
  rejected: "প্রত্যাখ্যাত (ভাবনা ফেরত)",
  cancelled: "বাতিল (ভাবনা ফেরত)",
};

/** Bangladeshi mobile: 01[3-9] + 8 digits (spaces/hyphens ignored). */
export function isValidBdMobile(raw: string): boolean {
  return /^01[3-9]\d{8}$/.test(raw.replace(/[\s-]/g, ""));
}

/** Minimum payout for a method type from the wallet settings. */
export function minPayoutFor(
  wallet: Pick<WalletInfo, "min_payout_mobile_vabna" | "min_payout_bank_vabna">,
  methodType: string,
): number {
  return methodType === "bank"
    ? wallet.min_payout_bank_vabna
    : wallet.min_payout_mobile_vabna;
}

/** An open payout blocks a new request and method edit/delete. */
export function hasOpenPayout(payouts: PayoutRequest[]): boolean {
  return payouts.some((p) => p.status === "pending" || p.status === "approved");
}
