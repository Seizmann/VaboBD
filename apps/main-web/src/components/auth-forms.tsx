"use client";

import { useEffect, useRef, useState } from "react";
import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { API_BASE, ApiError, apiPost, errorMessage, safeNext } from "@/lib/api";

function useSubmit() {
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const busyRef = useRef(false);
  async function run(fn: () => Promise<void>) {
    if (busyRef.current) return; // Enter-key resubmit while in flight
    busyRef.current = true;
    setError("");
    setBusy(true);
    try {
      await fn();
    } catch (e) {
      setError(e instanceof ApiError ? e.message : errorMessage("unknown"));
    } finally {
      busyRef.current = false;
      setBusy(false);
    }
  }
  return { error, busy, run, setError };
}

function GoogleButton() {
  return (
    <a className="google-btn" href={`${API_BASE}/api/v1/auth/google/start`}>
      Google দিয়ে চালিয়ে যান
    </a>
  );
}

export function LoginForm() {
  const router = useRouter();
  const params = useSearchParams();
  const { error, busy, run, setError } = useSubmit();
  const [needsTotp, setNeedsTotp] = useState(false);

  useEffect(() => {
    const err = params.get("error");
    if (err) setError(errorMessage(err));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        const f = new FormData(e.currentTarget);
        run(async () => {
          try {
            await apiPost("/api/v1/auth/login", {
              email: f.get("email"),
              password: f.get("password"),
              ...(needsTotp ? { totp_code: f.get("totp_code") } : {}),
            });
          } catch (err) {
            if (err instanceof ApiError && err.code === "totp_required") {
              setNeedsTotp(true);
            }
            throw err;
          }
          const next = safeNext(params.get("next"));
          if (next && next.startsWith("http")) {
            // OAuth authorize lives on the API host: full navigation so
            // the session cookie rides along to the consent redirect.
            window.location.assign(next);
            return;
          }
          router.push(next ?? "/");
          router.refresh();
        });
      }}
    >
      {error ? <div className="form-error" role="alert">{error}</div> : null}
      <div className="form-field">
        <label htmlFor="email">Email</label>
        <input id="email" name="email" type="email" required autoComplete="email" />
      </div>
      <div className="form-field">
        <label htmlFor="password">Password</label>
        <input id="password" name="password" type="password" required autoComplete="current-password" />
      </div>
      {needsTotp ? (
        <div className="form-field">
          <label htmlFor="totp_code">2FA code (authenticator app)</label>
          <input id="totp_code" name="totp_code" inputMode="numeric" autoComplete="one-time-code" required />
        </div>
      ) : null}
      <button className="primary-btn" type="submit" disabled={busy}>
        {busy ? "অপেক্ষা করুন..." : "Login করুন"}
      </button>
      <GoogleButton />
      <p className="form-alt">
        <Link href="/forgot-password">Password ভুলে গেছেন?</Link>
      </p>
      <p className="form-alt">
        Account নেই? <Link href="/register">Signup করুন</Link>
      </p>
    </form>
  );
}

export function RegisterForm() {
  const router = useRouter();
  const { error, busy, run } = useSubmit();
  const [done, setDone] = useState(false);
  if (done) {
    return (
      <div className="form-success" role="status">
        Account তৈরি হয়েছে! Email-এ verification link পাঠানো হয়েছে — link-এ
        click করে email verify করুন, তারপর পোস্ট লিখতে পারবেন।{" "}
        <Link href="/" style={{ fontWeight: 700 }}>হোমে যান</Link>
      </div>
    );
  }
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        const f = new FormData(e.currentTarget);
        run(async () => {
          await apiPost("/api/v1/auth/signup", {
            email: f.get("email"),
            username: f.get("username"),
            display_name: f.get("display_name"),
            password: f.get("password"),
          });
          setDone(true);
          router.refresh();
        });
      }}
    >
      {error ? <div className="form-error" role="alert">{error}</div> : null}
      <div className="form-field">
        <label htmlFor="display_name">নাম</label>
        <input id="display_name" name="display_name" required autoComplete="name" />
      </div>
      <div className="form-field">
        <label htmlFor="username">Username (ইংরেজি ছোট হাতের, সংখ্যা, _)</label>
        <input id="username" name="username" required pattern="[a-z][a-z0-9_]{2,31}" autoComplete="username" />
      </div>
      <div className="form-field">
        <label htmlFor="email">Email</label>
        <input id="email" name="email" type="email" required autoComplete="email" />
      </div>
      <div className="form-field">
        <label htmlFor="password">Password (কমপক্ষে ৮ অক্ষর)</label>
        <input id="password" name="password" type="password" required minLength={8} maxLength={128} autoComplete="new-password" />
      </div>
      <button className="primary-btn" type="submit" disabled={busy}>
        {busy ? "অপেক্ষা করুন..." : "Signup করুন"}
      </button>
      <GoogleButton />
      <p className="form-alt">
        Account আছে? <Link href="/login">Login করুন</Link>
      </p>
    </form>
  );
}

export function VerifyEmail() {
  const params = useSearchParams();
  const token = params.get("token");
  const [state, setState] = useState<"working" | "ok" | "fail">(
    token ? "working" : "fail",
  );
  const [message, setMessage] = useState(
    token ? "" : "Link-এ token নেই। Email-এর link-টি আবার খুলুন।",
  );
  useEffect(() => {
    if (!token) return;
    apiPost("/api/v1/auth/verify-email", { token })
      .then(() => setState("ok"))
      .catch((e) => {
        setState("fail");
        setMessage(e instanceof ApiError ? e.message : errorMessage("unknown"));
      });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  if (state === "working") return <p>Email verify হচ্ছে...</p>;
  if (state === "ok")
    return (
      <div className="form-success" role="status">
        Email verify হয়ে গেছে! এখন পোস্ট লিখতে ও comment করতে পারবেন।{" "}
        <Link href="/" style={{ fontWeight: 700 }}>হোমে যান</Link>
      </div>
    );
  return <div className="form-error" role="alert">{message}</div>;
}

export function ForgotPasswordForm() {
  const { error, busy, run } = useSubmit();
  const [done, setDone] = useState(false);
  if (done)
    return (
      <div className="form-success" role="status">
        এই email-এ account থাকলে password reset link পাঠানো হয়েছে। Inbox দেখুন।
      </div>
    );
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        const f = new FormData(e.currentTarget);
        run(async () => {
          await apiPost("/api/v1/auth/forgot-password", { email: f.get("email") });
          setDone(true);
        });
      }}
    >
      {error ? <div className="form-error" role="alert">{error}</div> : null}
      <div className="form-field">
        <label htmlFor="email">Email</label>
        <input id="email" name="email" type="email" required autoComplete="email" />
      </div>
      <button className="primary-btn" type="submit" disabled={busy}>
        {busy ? "অপেক্ষা করুন..." : "Reset link পাঠান"}
      </button>
    </form>
  );
}

export function ResetPasswordForm() {
  const params = useSearchParams();
  const router = useRouter();
  const { error, busy, run } = useSubmit();
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        const f = new FormData(e.currentTarget);
        run(async () => {
          await apiPost("/api/v1/auth/reset-password", {
            token: params.get("token") ?? "",
            password: f.get("password"),
          });
          router.push("/login");
        });
      }}
    >
      {error ? <div className="form-error" role="alert">{error}</div> : null}
      <div className="form-field">
        <label htmlFor="password">নতুন password (কমপক্ষে ৮ অক্ষর)</label>
        <input id="password" name="password" type="password" required minLength={8} maxLength={128} autoComplete="new-password" />
      </div>
      <button className="primary-btn" type="submit" disabled={busy}>
        {busy ? "অপেক্ষা করুন..." : "Password বদলান"}
      </button>
    </form>
  );
}

export function GoogleCompleteForm() {
  const router = useRouter();
  const { error, busy, run } = useSubmit();
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        const f = new FormData(e.currentTarget);
        run(async () => {
          await apiPost("/api/v1/auth/google/complete", {
            username: f.get("username"),
            display_name: f.get("display_name"),
          });
          router.push("/");
          router.refresh();
        });
      }}
    >
      {error ? <div className="form-error" role="alert">{error}</div> : null}
      <p style={{ marginBottom: 16 }}>
        প্রায় শেষ! VaboBD-তে আপনার username বেছে নিন।
      </p>
      <div className="form-field">
        <label htmlFor="display_name">নাম</label>
        <input id="display_name" name="display_name" autoComplete="name" />
      </div>
      <div className="form-field">
        <label htmlFor="username">Username (ইংরেজি ছোট হাতের, সংখ্যা, _)</label>
        <input id="username" name="username" required pattern="[a-z][a-z0-9_]{2,31}" autoComplete="username" />
      </div>
      <button className="primary-btn" type="submit" disabled={busy}>
        {busy ? "অপেক্ষা করুন..." : "শেষ করুন"}
      </button>
    </form>
  );
}
