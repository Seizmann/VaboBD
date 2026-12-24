import { useCallback, useState } from "react";
import { apiRequest, type Me } from "../lib/api";
import {
  formatDateTime,
  formatSettingValue,
  normalizeSettings,
  parseSettingValue,
  settingKind,
  type Setting,
} from "../lib/helpers";
import { useAsync } from "../lib/useAsync";
import { Alert, Empty, Loading, PageTitle } from "../components/ui";

const SENSITIVE_KEY = /earning|payout|mcp|rate/i;

function SettingRow({
  setting,
  readOnly,
  onSaved,
}: {
  setting: Setting;
  readOnly: boolean;
  onSaved: () => Promise<void>;
}) {
  const kind = settingKind(setting.value);
  const [raw, setRaw] = useState(() => formatSettingValue(setting.value));
  const [checked, setChecked] = useState(setting.value === true);
  const [error, setError] = useState<string | null>(null);
  const [saved, setSaved] = useState(false);
  const [busy, setBusy] = useState(false);

  const dirty =
    kind === "boolean" ? checked !== (setting.value === true) : raw !== formatSettingValue(setting.value);

  const save = async () => {
    setError(null);
    setSaved(false);
    let value: unknown;
    try {
      value = kind === "boolean" ? checked : parseSettingValue(setting.value, raw);
    } catch (e) {
      setError(e instanceof Error ? e.message : "মানটি ঠিক নয়।");
      return;
    }
    if (
      SENSITIVE_KEY.test(setting.key) &&
      !window.confirm(
        `“${setting.key}” বদলে ${JSON.stringify(value)} করবেন? এটি earning/payout/MCP-তে প্রভাব ফেলতে পারে।`,
      )
    ) {
      return;
    }
    setBusy(true);
    try {
      await apiRequest(
        "PATCH",
        `/api/v1/admin/settings/${encodeURIComponent(setting.key)}`,
        { value },
      );
      setSaved(true);
      await onSaved();
    } catch (e) {
      setError(e instanceof Error ? e.message : "সংরক্ষণ করা যায়নি।");
    } finally {
      setBusy(false);
    }
  };

  return (
    <article className="card">
      <div className="card-head">
        <h3 className="card-title mono">{setting.key}</h3>
        <span className="muted">{kind}</span>
      </div>
      {setting.description && <p className="muted">{setting.description}</p>}
      {setting.updated_at && (
        <p className="muted">সর্বশেষ বদল: {formatDateTime(setting.updated_at)}</p>
      )}
      <div className="action-row">
        {kind === "boolean" ? (
          <label className="switch-label">
            <input
              type="checkbox"
              disabled={readOnly}
              checked={checked}
              onChange={(e) => setChecked(e.target.checked)}
            />
            {checked ? "চালু (true)" : "বন্ধ (false)"}
          </label>
        ) : kind === "json" ? (
          <textarea
            className="input grow mono"
            disabled={readOnly}
            rows={3}
            value={raw}
            onChange={(e) => setRaw(e.target.value)}
            aria-label={setting.key}
          />
        ) : (
          <input
            className="input grow"
            disabled={readOnly}
            type={kind === "number" ? "number" : "text"}
            step={kind === "number" ? "any" : undefined}
            value={raw}
            onChange={(e) => setRaw(e.target.value)}
            aria-label={setting.key}
          />
        )}
        <button
          className="btn btn-primary"
          disabled={!dirty || busy || readOnly}
          onClick={() => void save()}
        >
          {busy ? "সংরক্ষণ হচ্ছে…" : "সংরক্ষণ করুন"}
        </button>
      </div>
      {readOnly && (
        <Alert kind="info">Moderator হিসেবে আপনি শুধু দেখতে পারবেন; বদলাতে admin লাগবে।</Alert>
      )}
      {error && <Alert kind="error">{error}</Alert>}
      {saved && !dirty && <Alert kind="success">সংরক্ষণ হয়েছে।</Alert>}
    </article>
  );
}

export default function Settings({ me }: { me: Me }) {
  const readOnly = me.role !== "admin";
  const loader = useCallback(async () => {
    const data = await apiRequest<unknown>("GET", "/api/v1/admin/settings");
    return normalizeSettings(data);
  }, []);
  const { data: settings, error, loading, reload } = useAsync(loader);

  return (
    <section>
      <PageTitle title="সেটিংস">
        <button className="btn btn-ghost" onClick={() => void reload()}>
          Refresh
        </button>
      </PageTitle>
      <p className="muted intro">
        মানগুলো JSON type অনুযায়ী সংরক্ষিত হয় — সংখ্যা সংখ্যা হিসেবেই, true/false boolean হিসেবেই।
      </p>
      {readOnly && (
        <Alert kind="info">Moderator হিসেবে আপনি শুধু দেখতে পারবেন; বদলাতে admin লাগবে।</Alert>
      )}
      {error && <Alert kind="error">{error}</Alert>}
      {loading && !settings && <Loading />}
      {settings && settings.length === 0 && <Empty text="কোনো setting পাওয়া যায়নি।" />}
      <div className="card-list">
        {settings?.map((s) => (
          <SettingRow
            key={`${s.key}:${JSON.stringify(s.value)}`}
            setting={s}
            readOnly={readOnly}
            onSaved={reload}
          />
        ))}
      </div>
    </section>
  );
}
