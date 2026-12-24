import { useCallback } from "react";
import { apiRequest } from "../lib/api";
import { flattenStats } from "../lib/helpers";
import { useAsync } from "../lib/useAsync";
import { Alert, Empty, Loading, PageTitle } from "../components/ui";

export default function Dashboard() {
  const loader = useCallback(async () => {
    const data = await apiRequest<unknown>("GET", "/api/v1/admin/stats");
    return flattenStats(data);
  }, []);
  const { data: cards, error, loading, reload } = useAsync(loader);

  return (
    <section>
      <PageTitle title="ড্যাশবোর্ড">
        <button className="btn btn-ghost" onClick={() => void reload()}>
          Refresh
        </button>
      </PageTitle>
      {error && <Alert kind="error">{error}</Alert>}
      {loading && !cards && <Loading />}
      {cards && cards.length === 0 && !error && (
        <Empty text="এখনো কোনো পরিসংখ্যান পাওয়া যায়নি।" />
      )}
      {cards && cards.length > 0 && (
        <div className="stat-grid">
          {cards.map((c) => (
            <div className="stat-card" key={c.key}>
              <div className="stat-value">{c.value}</div>
              <div className="stat-label">{c.label}</div>
            </div>
          ))}
        </div>
      )}
      <div className="quick-links">
        <a className="quick-link" href="#/moderation">Moderation queue দেখুন →</a>
        <a className="quick-link" href="#/trainer">Trainer আবেদন দেখুন →</a>
        <a className="quick-link" href="#/users">ব্যবহারকারী খুঁজুন →</a>
      </div>
    </section>
  );
}
