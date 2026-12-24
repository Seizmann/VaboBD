// Pure helpers for the admin SPA (unit-tested in helpers.test.ts).

export function formatDateTime(iso: string | null | undefined): string {
  if (!iso) return "—";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "—";
  return new Intl.DateTimeFormat("bn-BD", {
    day: "numeric",
    month: "short",
    year: "numeric",
    hour: "numeric",
    minute: "2-digit",
  }).format(d);
}

export function formatCount(n: number): string {
  return new Intl.NumberFormat("bn-BD").format(n);
}

// --- Settings ---

export interface Setting {
  key: string;
  value: unknown;
  description?: string;
  updated_at?: string;
}

/**
 * Normalise GET /api/v1/admin/settings into a list. Accepts
 * {settings: [{key,value,...}]}, {settings: {key: value}}, a bare array,
 * a bare {key: value} map, and any of those under a {data: ...} wrapper.
 */
export function normalizeSettings(payload: unknown): Setting[] {
  const root =
    payload && typeof payload === "object" && !Array.isArray(payload) &&
    "data" in (payload as Record<string, unknown>)
      ? (payload as Record<string, unknown>).data
      : payload;
  const inner =
    root && typeof root === "object" && !Array.isArray(root) &&
    "settings" in (root as Record<string, unknown>)
      ? (root as Record<string, unknown>).settings
      : root;
  if (Array.isArray(inner)) {
    return inner
      .filter(
        (s): s is Setting =>
          !!s && typeof s === "object" && typeof (s as Setting).key === "string",
      )
      .map((s) => ({ ...s }));
  }
  if (inner && typeof inner === "object") {
    return Object.entries(inner as Record<string, unknown>).map(
      ([key, value]) =>
        value && typeof value === "object" && !Array.isArray(value) &&
        "value" in (value as Record<string, unknown>)
          ? { key, ...(value as Record<string, unknown>) } as Setting
          : { key, value },
    );
  }
  return [];
}

export type SettingKind = "boolean" | "number" | "string" | "json";

export function settingKind(value: unknown): SettingKind {
  if (typeof value === "boolean") return "boolean";
  if (typeof value === "number") return "number";
  if (typeof value === "string") return "string";
  return "json";
}

/** Text shown in the editor input for a setting value. */
export function formatSettingValue(value: unknown): string {
  if (typeof value === "string") return value;
  return JSON.stringify(value) ?? "";
}

/**
 * Parse editor text back into a typed value, keeping the original JSON type.
 * Throws a Bangla Error message on invalid input.
 */
export function parseSettingValue(original: unknown, raw: string): unknown {
  const kind = settingKind(original);
  const text = raw.trim();
  if (kind === "boolean") {
    if (text === "true") return true;
    if (text === "false") return false;
    throw new Error("শুধু true বা false দেওয়া যাবে।");
  }
  if (kind === "number") {
    if (text === "") throw new Error("সংখ্যা দিন।");
    const n = Number(text);
    if (!Number.isFinite(n)) throw new Error("ঠিকমতো সংখ্যা দিন।");
    return n;
  }
  if (kind === "string") return raw;
  let parsed: unknown;
  try {
    parsed = JSON.parse(text);
  } catch {
    throw new Error("JSON ঠিকমতো লিখুন।");
  }
  if (Array.isArray(original) !== Array.isArray(parsed)) {
    throw new Error(
      Array.isArray(original) ? "JSON array দিতে হবে।" : "JSON object দিতে হবে।",
    );
  }
  return parsed;
}

// --- Dashboard stats ---

export interface StatCard {
  key: string;
  label: string;
  value: string;
}

const STAT_LABELS: Record<string, string> = {
  users_total: "মোট ব্যবহারকারী",
  total_users: "মোট ব্যবহারকারী",
  trainers_total: "মোট Trainer",
  founding_trainers_total: "Founding Trainer",
  posts_total: "মোট পোস্ট",
  comments_total: "মোট মন্তব্য",
  users: "ব্যবহারকারী",
  users_today: "আজকের নতুন ব্যবহারকারী",
  new_users_today: "আজকের নতুন ব্যবহারকারী",
  total_posts: "মোট পোস্ট",
  posts: "পোস্ট",
  posts_today: "আজকের পোস্ট",
  published_posts: "প্রকাশিত পোস্ট",
  pending_posts: "অপেক্ষমাণ পোস্ট",
  pending_review: "Review-এর অপেক্ষায়",
  pending_moderation: "Moderation-এর অপেক্ষায়",
  open_reports: "খোলা report",
  reports: "Report",
  total_views: "মোট view",
  views: "View",
  views_today: "আজকের view",
  comments: "মন্তব্য",
  total_comments: "মোট মন্তব্য",
  trainer_applications: "Trainer আবেদন",
  pending_trainer_applications: "অপেক্ষমাণ Trainer আবেদন",
  trainers: "Trainer",
  categories: "Category",
  email_queued: "Queue-তে email",
  queued_emails: "Queue-তে email",
  failed_emails: "ব্যর্থ email",
  storage_bytes: "Storage (byte)",
  payout_requests: "Payout অনুরোধ",
  pending_payouts: "অপেক্ষমাণ payout",
};

function humanizeKey(key: string): string {
  return key.replace(/_/g, " ").replace(/\b\w/g, (c) => c.toUpperCase());
}

/**
 * Flatten GET /api/v1/admin/stats into display cards. Accepts a bare object,
 * {stats: {...}}, {data: {...}}, one level of nesting (e.g. {today: {...}}),
 * and scalar number/string/boolean values.
 */
export function flattenStats(payload: unknown): StatCard[] {
  let root: unknown = payload;
  if (root && typeof root === "object" && !Array.isArray(root)) {
    const rec = root as Record<string, unknown>;
    if ("data" in rec) root = rec.data;
    if (root && typeof root === "object" && !Array.isArray(root)) {
      const rec2 = root as Record<string, unknown>;
      if ("stats" in rec2) root = rec2.stats;
    }
  }
  if (!root || typeof root !== "object" || Array.isArray(root)) return [];
  const cards: StatCard[] = [];
  const push = (key: string, value: unknown) => {
    if (typeof value === "number") {
      cards.push({ key, label: STAT_LABELS[key] ?? humanizeKey(key), value: formatCount(value) });
    } else if (typeof value === "boolean") {
      cards.push({ key, label: STAT_LABELS[key] ?? humanizeKey(key), value: value ? "হ্যাঁ" : "না" });
    } else if (typeof value === "string" && value !== "") {
      cards.push({ key, label: STAT_LABELS[key] ?? humanizeKey(key), value });
    }
  };
  const GROUP_LABELS: Record<string, string> = {
    users_by_status: "ব্যবহারকারী",
    users_by_role: "Role অনুযায়ী ব্যবহারকারী",
    posts_by_status: "পোস্ট",
    reports_by_status: "Report",
    comments_by_status: "মন্তব্য",
  };
  for (const [key, value] of Object.entries(root as Record<string, unknown>)) {
    if (value && typeof value === "object" && !Array.isArray(value)) {
      const group = GROUP_LABELS[key];
      for (const [subKey, subValue] of Object.entries(
        value as Record<string, unknown>,
      )) {
        if (group && typeof subValue === "number") {
          const subLabel =
            STATUS_LABELS[subKey] ?? ROLE_LABELS[subKey] ?? humanizeKey(subKey);
          cards.push({
            key: `${key}.${subKey}`,
            label: `${group}: ${subLabel}`,
            value: formatCount(subValue),
          });
        } else {
          push(subKey, subValue);
        }
      }
    } else {
      push(key, value);
    }
  }
  return cards;
}

// --- Bangla labels for enum values ---

export const ROLE_LABELS: Record<string, string> = {
  user: "সাধারণ ব্যবহারকারী",
  moderator: "Moderator",
  admin: "Admin",
};

export const STATUS_LABELS: Record<string, string> = {
  active: "সক্রিয়",
  suspended: "স্থগিত",
  banned: "নিষিদ্ধ",
  deleted: "মুছে ফেলা",
  pending: "অপেক্ষমাণ",
  published: "প্রকাশিত",
  rejected: "প্রত্যাখ্যাত",
  hidden: "লুকানো",
  draft: "খসড়া",
  open: "খোলা",
  reviewing: "দেখা হচ্ছে",
  resolved: "সমাধান হয়েছে",
  dismissed: "খারিজ",
  approved: "অনুমোদিত",
  queued: "Queue-তে",
  sending: "পাঠানো হচ্ছে",
  sent: "পাঠানো হয়েছে",
  failed: "ব্যর্থ",
};

export const TRUST_LABELS: Record<string, string> = {
  new: "নতুন",
  trusted: "বিশ্বস্ত (trusted)",
};

export const TRAINER_LABELS: Record<string, string> = {
  none: "Trainer নন",
  pending: "আবেদন অপেক্ষমাণ",
  approved: "Trainer",
  revoked: "Trainer badge বাতিল",
};

export function label(map: Record<string, string>, value: string | undefined): string {
  if (!value) return "—";
  return map[value] ?? value;
}

// --- Wallet / Vabna (step 13) ---

/** "৫,০০০ ভাবনা" */
export function formatVabna(vabna: number): string {
  return `${formatCount(vabna)} ভাবনা`;
}

/** Poisha -> "৳৫০০" / "৳১০.৫০" (paisa only when non-zero). */
export function formatPoisha(poisha: number): string {
  const sign = poisha < 0 ? "-" : "";
  const abs = Math.abs(Math.trunc(poisha));
  const taka = Math.floor(abs / 100);
  const paisa = abs % 100;
  if (paisa === 0) return `${sign}৳${formatCount(taka)}`;
  return `${sign}৳${formatCount(taka)}.${formatCount(paisa).padStart(2, "০")}`;
}

/** 1000 poisha/100 Vabna -> "১০০ ভাবনা = ৳১০". */
export function formatRate(poishaPer100Vabna: number): string {
  return `${formatCount(100)} ভাবনা = ${formatPoisha(poishaPer100Vabna)}`;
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

// --- Payouts (step 14) ---

export const PAYOUT_METHOD_LABELS: Record<string, string> = {
  bkash: "bKash",
  nagad: "Nagad",
  rocket: "Rocket",
  bank: "Bank",
};

export const PAYOUT_STATUS_LABELS: Record<string, string> = {
  pending: "অপেক্ষমাণ",
  approved: "অনুমোদিত",
  paid: "সম্পন্ন",
  rejected: "প্রত্যাখ্যাত",
  cancelled: "বাতিল",
};

export const PAYOUT_QUEUE_TABS = [
  "pending",
  "approved",
  "paid",
  "rejected",
  "cancelled",
] as const;
