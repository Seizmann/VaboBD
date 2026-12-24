import { useEffect, useRef, useState } from "react";
import {
  ApiError,
  login,
  logout,
  totpConfirm,
  totpSetup,
  type Me,
  type TotpSetup,
} from "../lib/api";
import { Alert } from "./ui";

export function LoginForm({ onLogin }: { onLogin: (me: Me) => void }) {
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [totpNeeded, setTotpNeeded] = useState(false);
  const [code, setCode] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    setBusy(true);
    try {
      const me = await login(email.trim(), password, totpNeeded ? code.trim() : undefined);
      onLogin(me);
    } catch (err) {
      if (err instanceof ApiError && err.code === "totp_required") {
        setTotpNeeded(true);
        setError(err.message);
      } else {
        setError(err instanceof Error ? err.message : "Login করা যায়নি।");
      }
    } finally {
      setBusy(false);
    }
  };

  return (
    <main className="auth-shell">
      <form className="auth-card" onSubmit={(e) => void submit(e)}>
        <h1 className="auth-logo">
          VaboBD<span className="dot-top">.top</span>
        </h1>
        <p className="muted">Admin panel — শুধু admin ও moderator-দের জন্য।</p>
        {error && <Alert kind="error">{error}</Alert>}
        <label className="field">
          <span>Email</span>
          <input
            className="input"
            type="email"
            autoComplete="username"
            required
            value={email}
            onChange={(e) => setEmail(e.target.value)}
          />
        </label>
        <label className="field">
          <span>Password</span>
          <input
            className="input"
            type="password"
            autoComplete="current-password"
            required
            value={password}
            onChange={(e) => setPassword(e.target.value)}
          />
        </label>
        {totpNeeded && (
          <label className="field">
            <span>2FA code (authenticator app)</span>
            <input
              className="input mono"
              inputMode="numeric"
              autoComplete="one-time-code"
              placeholder="123456"
              required
              autoFocus
              value={code}
              onChange={(e) => setCode(e.target.value)}
            />
          </label>
        )}
        <button className="btn btn-primary btn-block" type="submit" disabled={busy}>
          {busy ? "Login হচ্ছে…" : totpNeeded ? "Code দিয়ে login করুন" : "Login করুন"}
        </button>
      </form>
    </main>
  );
}

export function TotpSetupScreen({
  me,
  onDone,
  onLogout,
}: {
  me: Me;
  onDone: () => Promise<void>;
  onLogout: () => void;
}) {
  const [setup, setSetup] = useState<TotpSetup | null>(null);
  const [code, setCode] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  // POST /totp/setup rotates the secret on every call, so it must run once
  // per mount (React StrictMode double-invokes effects in dev).
  const started = useRef(false);

  const start = async () => {
    setError(null);
    try {
      setSetup(await totpSetup());
    } catch (err) {
      setError(err instanceof Error ? err.message : "2FA setup শুরু করা যায়নি।");
    }
  };

  useEffect(() => {
    if (started.current) return;
    started.current = true;
    void start();
  }, []);

  const confirm = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    setBusy(true);
    try {
      await totpConfirm(code.trim());
      await onDone();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Code যাচাই করা যায়নি।");
    } finally {
      setBusy(false);
    }
  };

  return (
    <main className="auth-shell">
      <form className="auth-card" onSubmit={(e) => void confirm(e)}>
        <h1 className="auth-title">2FA চালু করুন</h1>
        <p className="muted">
          {me.display_name || me.username}, admin/moderator account-এ two-factor
          authentication বাধ্যতামূলক। নিচের secret-টি authenticator app-এ (যেমন
          Google Authenticator) যোগ করুন, তারপর app-এর 6 সংখ্যার code দিয়ে নিশ্চিত করুন।
        </p>
        {error && <Alert kind="error">{error}</Alert>}
        {!setup && !error && <p className="muted">Secret তৈরি হচ্ছে…</p>}
        {setup && (
          <>
            <label className="field">
              <span>Secret key</span>
              <input className="input mono" readOnly value={setup.secret} onFocus={(e) => e.target.select()} />
            </label>
            <label className="field">
              <span>otpauth URL</span>
              <textarea
                className="input mono"
                readOnly
                rows={3}
                value={setup.otpauth_url}
                onFocus={(e) => e.target.select()}
              />
            </label>
            <label className="field">
              <span>Authenticator app-এর code</span>
              <input
                className="input mono"
                inputMode="numeric"
                autoComplete="one-time-code"
                placeholder="123456"
                required
                value={code}
                onChange={(e) => setCode(e.target.value)}
              />
            </label>
            <button className="btn btn-primary btn-block" type="submit" disabled={busy}>
              {busy ? "যাচাই হচ্ছে…" : "2FA নিশ্চিত করুন"}
            </button>
            <button
              className="btn btn-ghost btn-block"
              type="button"
              onClick={() => void start()}
            >
              নতুন secret নিন
            </button>
          </>
        )}
        <button className="btn btn-ghost btn-block" type="button" onClick={onLogout}>
          Logout
        </button>
      </form>
    </main>
  );
}

export function DeniedScreen({ me, onLogout }: { me: Me; onLogout: () => void }) {
  return (
    <main className="auth-shell">
      <div className="auth-card">
        <h1 className="auth-title">প্রবেশাধিকার নেই</h1>
        <p className="muted">
          {me.display_name || me.username}, আপনার account-টি সাধারণ ব্যবহারকারীর।
          Admin panel শুধু admin ও moderator-দের জন্য। ভুল account দিয়ে login করে
          থাকলে logout করে সঠিক account দিয়ে আবার login করুন।
        </p>
        <button className="btn btn-primary btn-block" type="button" onClick={onLogout}>
          Logout
        </button>
      </div>
    </main>
  );
}

export async function doLogout(): Promise<void> {
  try {
    await logout();
  } catch {
    // Session may already be gone; the UI returns to the login screen either way.
  }
}
