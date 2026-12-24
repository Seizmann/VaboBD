import { useCallback, useEffect, useState } from "react";
import { fetchMe, type Me } from "./lib/api";
import { label, ROLE_LABELS } from "./lib/helpers";
import { DeniedScreen, doLogout, LoginForm, TotpSetupScreen } from "./components/auth";
import { Alert, Loading } from "./components/ui";
import AuditLog from "./pages/AuditLog";
import Dashboard from "./pages/Dashboard";
import EmailOutbox from "./pages/EmailOutbox";
import SearchInsight from "./pages/SearchInsight";
import Moderation from "./pages/Moderation";
import Settings from "./pages/Settings";
import TrainerApplications from "./pages/TrainerApplications";
import Users from "./pages/Users";
import Wallet from "./pages/Wallet";
import Payouts from "./pages/Payouts";

type Route =
  | "dashboard"
  | "moderation"
  | "users"
  | "trainer"
  | "settings"
  | "audit"
  | "email"
  | "search"
  | "wallet"
  | "payouts";

const NAV: { route: Route; label: string; adminOnly: boolean }[] = [
  { route: "dashboard", label: "ড্যাশবোর্ড", adminOnly: false },
  { route: "moderation", label: "Moderation", adminOnly: false },
  { route: "users", label: "ব্যবহারকারী", adminOnly: false },
  { route: "trainer", label: "Trainer আবেদন", adminOnly: false },
  { route: "settings", label: "সেটিংস", adminOnly: false },
  { route: "audit", label: "Audit log", adminOnly: true },
  { route: "email", label: "Email outbox", adminOnly: true },
  { route: "search", label: "Search insight", adminOnly: false },
  { route: "wallet", label: "ভাবনা wallet", adminOnly: false },
  { route: "payouts", label: "Payout", adminOnly: true },
];

function routeFromHash(): Route {
  const hash = window.location.hash.replace(/^#\/?/, "");
  const found = NAV.find((n) => n.route === hash);
  return found ? found.route : "dashboard";
}

export default function App() {
  const [me, setMe] = useState<Me | null>(null);
  const [booting, setBooting] = useState(true);
  const [bootError, setBootError] = useState<string | null>(null);
  const [route, setRoute] = useState<Route>(() => routeFromHash());

  const refreshMe = useCallback(async () => {
    const current = await fetchMe();
    setMe(current);
  }, []);

  useEffect(() => {
    let cancelled = false;
    fetchMe()
      .then((current) => {
        if (!cancelled) setMe(current);
      })
      .catch((e: unknown) => {
        if (!cancelled)
          setBootError(e instanceof Error ? e.message : "Server-এ পৌঁছানো যাচ্ছে না।");
      })
      .finally(() => {
        if (!cancelled) setBooting(false);
      });
    return () => {
      cancelled = true;
    };
  }, []);

  useEffect(() => {
    const onHash = () => setRoute(routeFromHash());
    window.addEventListener("hashchange", onHash);
    return () => window.removeEventListener("hashchange", onHash);
  }, []);

  const handleLogout = useCallback(async () => {
    await doLogout();
    setMe(null);
    window.location.hash = "#/";
  }, []);

  if (booting) {
    return (
      <main className="auth-shell">
        <Loading text="যাচাই হচ্ছে…" />
      </main>
    );
  }
  if (bootError) {
    return (
      <main className="auth-shell">
        <div className="auth-card">
          <Alert kind="error">{bootError}</Alert>
          <button
            className="btn btn-primary btn-block"
            onClick={() => window.location.reload()}
          >
            আবার চেষ্টা করুন
          </button>
        </div>
      </main>
    );
  }
  if (!me) return <LoginForm onLogin={setMe} />;
  if (me.role !== "admin" && me.role !== "moderator") {
    return <DeniedScreen me={me} onLogout={() => void handleLogout()} />;
  }
  if (me.totp_setup_required) {
    return (
      <TotpSetupScreen
        me={me}
        onDone={refreshMe}
        onLogout={() => void handleLogout()}
      />
    );
  }

  const isAdmin = me.role === "admin";
  const visibleNav = NAV.filter((n) => isAdmin || !n.adminOnly);
  const activeRoute: Route =
    !isAdmin && NAV.find((n) => n.route === route)?.adminOnly ? "dashboard" : route;

  return (
    <div className="shell">
      <header className="topbar">
        <a className="logo" href="#/">
          VaboBD<span className="dot-top">.top</span>
          <span className="logo-sub">Admin</span>
        </a>
        <div className="topbar-user">
          <span className="muted">
            {me.display_name || me.username} · {label(ROLE_LABELS, me.role)}
          </span>
          <button className="btn btn-ghost" onClick={() => void handleLogout()}>
            Logout
          </button>
        </div>
      </header>
      <nav className="main-nav" aria-label="Admin">
        {visibleNav.map((n) => (
          <a
            key={n.route}
            href={`#/${n.route === "dashboard" ? "" : n.route}`}
            className={`nav-link${activeRoute === n.route ? " active" : ""}`}
          >
            {n.label}
          </a>
        ))}
      </nav>
      <main className="content">
        {activeRoute === "dashboard" && <Dashboard />}
        {activeRoute === "moderation" && <Moderation me={me} />}
        {activeRoute === "users" && <Users me={me} />}
        {activeRoute === "trainer" && <TrainerApplications me={me} />}
        {activeRoute === "settings" && <Settings me={me} />}
        {activeRoute === "audit" && <AuditLog />}
        {activeRoute === "email" && <EmailOutbox />}
        {activeRoute === "search" && <SearchInsight isAdmin={isAdmin} />}
        {activeRoute === "wallet" && <Wallet isAdmin={isAdmin} />}
        {activeRoute === "payouts" && isAdmin && <Payouts />}
      </main>
      <footer className="footer muted">
        VaboBD admin — সব কাজ audit log-এ recorded হয়।
      </footer>
    </div>
  );
}
