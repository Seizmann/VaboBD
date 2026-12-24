// API client for the Go backend. Same patterns as apps/main-web/src/lib/api.ts:
// session cookie via credentials:"include", error envelope {error:{code,message}}.
// Admin endpoints (roadmap step 10) are being built in parallel, so response
// handling is defensive: bare objects, {data:...} wrappers, and several list
// key spellings are all accepted (see unwrapData / listFrom).

export const API_BASE = (
  import.meta.env.VITE_API_BASE_URL as string | undefined
)?.replace(/\/$/, "") ?? "https://api.vabobd.top";

export class ApiError extends Error {
  code: string;
  status: number;
  constructor(code: string, message: string, status = 0) {
    super(message);
    this.code = code;
    this.status = status;
  }
}

const ERROR_MESSAGES: Record<string, string> = {
  invalid_credentials: "Email বা password ভুল। আবার চেষ্টা করুন।",
  account_not_active: "Account-টি সক্রিয় নয়।",
  totp_required: "Authenticator app-এর 6 সংখ্যার code দিন।",
  totp_invalid: "2FA code ভুল। আবার চেষ্টা করুন।",
  totp_already_enabled: "2FA আগেই চালু আছে।",
  totp_not_setup: "আগে 2FA setup শুরু করুন।",
  totp_mandatory: "Admin/moderator account-এ 2FA বাধ্যতামূলক।",
  totp_setup_required: "আগে 2FA setup সম্পূর্ণ করুন।",
  invalid_setting_value: "Setting-এর মানটি ঠিক নয়।",
  invalid_cursor: "Page-টি আর বৈধ নয়। Refresh করুন।",
  rate_limited: "অনেকবার চেষ্টা হয়েছে। কিছুক্ষণ পরে আবার চেষ্টা করুন।",
  validation_error: "তথ্যগুলো ঠিকমতো দিন।",
  invalid_input: "তথ্যগুলো ঠিকমতো দিন।",
  invalid_status: "Status-টি ঠিক নয়।",
  reason_required: "কারণ লেখা বাধ্যতামূলক।",
  invalid_state: "এই অবস্থায় কাজটি করা যাবে না। হয়তো আগেই হয়ে গেছে — refresh করুন।",
  unauthorized: "আগে login করুন।",
  forbidden: "এই কাজের অনুমতি আপনার role-এর নেই।",
  csrf_origin_mismatch: "Origin অনুমোদিত নয়। সঠিক domain থেকে খুলুন।",
  not_found: "পাওয়া যায়নি।",
  network: "Server-এ পৌঁছানো যাচ্ছে না। Internet connection দেখুন।",
  transaction_id_required: "Transaction ID (TrxID) দেওয়া বাধ্যতামূলক।",
  payout_open_exists: "ব্যবহারকারীর একটি payout অনুরোধ ইতিমধ্যে চলমান আছে।",
  below_minimum: "পরিমাণ সর্বনিম্ন payout-এর চেয়ে কম।",
  insufficient_balance: "Withdrawable balance যথেষ্ট নয়।",
};

export function errorMessage(code: string, fallback?: string): string {
  return (
    ERROR_MESSAGES[code] ??
    fallback ??
    "কিছু একটা ভুল হয়েছে। আবার চেষ্টা করুন।"
  );
}

/** JSON request with the shared .vabobd.top session cookie (any method). */
export async function apiRequest<T = unknown>(
  method: string,
  path: string,
  body?: Record<string, unknown>,
): Promise<T> {
  let res: Response;
  try {
    res = await fetch(`${API_BASE}${path}`, {
      method,
      credentials: "include",
      headers: body ? { "Content-Type": "application/json" } : undefined,
      body: body ? JSON.stringify(body) : undefined,
    });
  } catch {
    throw new ApiError("network", errorMessage("network"));
  }
  const data = (await res.json().catch(() => ({}))) as {
    error?: { code?: string; message?: string };
  } & T;
  if (!res.ok) {
    const code = data.error?.code ?? "unknown";
    throw new ApiError(code, errorMessage(code, data.error?.message), res.status);
  }
  return data;
}

function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === "object" && v !== null && !Array.isArray(v);
}

/** Accept both a bare object and a {data: ...} wrapper. */
export function unwrapData<T>(payload: unknown): T {
  if (isRecord(payload) && "data" in payload) return payload.data as T;
  return payload as T;
}

/**
 * Extract a list from the shapes the backend uses or may use:
 * a bare array, {<key>: [...]}, {data: [...]}, {data: {<key>: [...]}},
 * or the generic {items|results: [...]}.
 */
export function listFrom<T>(payload: unknown, ...keys: string[]): T[] {
  if (Array.isArray(payload)) return payload as T[];
  if (!isRecord(payload)) return [];
  for (const key of [...keys, "items", "results"]) {
    if (Array.isArray(payload[key])) return payload[key] as T[];
  }
  if ("data" in payload) return listFrom<T>(payload.data, ...keys);
  return [];
}

/** Opaque pagination cursor from a list response, if any. */
export function nextCursorFrom(payload: unknown): string | null {
  if (!isRecord(payload)) return null;
  if (typeof payload.next_cursor === "string" && payload.next_cursor) {
    return payload.next_cursor;
  }
  if ("data" in payload) return nextCursorFrom(payload.data);
  return null;
}

// --- Shared shapes (verified against backend code where it exists) ---

export interface Me {
  id: string;
  email: string;
  username: string;
  display_name: string;
  role: string; // user | moderator | admin
  trust_level: string;
  trainer_status: string;
  email_verified: boolean;
  totp_enabled?: boolean;
  totp_setup_required?: boolean;
}

export async function fetchMe(): Promise<Me | null> {
  try {
    const data = await apiRequest<unknown>("GET", "/api/v1/auth/me");
    return unwrapData<Me>(data);
  } catch (e) {
    if (e instanceof ApiError && e.status === 401) return null;
    throw e;
  }
}

export async function login(
  email: string,
  password: string,
  totpCode?: string,
): Promise<Me> {
  const body: Record<string, unknown> = { email, password };
  if (totpCode) body.totp_code = totpCode;
  const data = await apiRequest<unknown>("POST", "/api/v1/auth/login", body);
  return unwrapData<Me>(data);
}

export async function logout(): Promise<void> {
  await apiRequest("POST", "/api/v1/auth/logout", {});
}

export interface TotpSetup {
  secret: string;
  otpauth_url: string;
}

export async function totpSetup(): Promise<TotpSetup> {
  const data = await apiRequest<unknown>("POST", "/api/v1/auth/totp/setup", {});
  return unwrapData<TotpSetup>(data);
}

export async function totpConfirm(code: string): Promise<void> {
  await apiRequest("POST", "/api/v1/auth/totp/confirm", { code });
}
