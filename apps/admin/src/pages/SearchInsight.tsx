import { useCallback, useEffect, useState } from "react";
import { apiRequest, listFrom } from "../lib/api";
import { formatCount, formatDateTime } from "../lib/helpers";
import { Alert, Empty, Loading, PageTitle } from "../components/ui";

interface ZeroResult {
  query: string;
  hits: number;
  last_seen: string;
}
interface Synonym {
  id: string;
  term: string;
  synonyms: string[];
}

// Search insight (step 11): zero-result queries + Bangla/Banglish synonyms.
export default function SearchInsight({ isAdmin }: { isAdmin: boolean }) {
  const [zero, setZero] = useState<ZeroResult[]>([]);
  const [synonyms, setSynonyms] = useState<Synonym[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [term, setTerm] = useState("");
  const [syns, setSyns] = useState("");
  const [busy, setBusy] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const [z, s] = await Promise.all([
        apiRequest<unknown>("GET", "/api/v1/admin/search/zero-results?limit=50"),
        apiRequest<unknown>("GET", "/api/v1/admin/search/synonyms"),
      ]);
      setZero(listFrom<ZeroResult>(z, "zero_results"));
      setSynonyms(listFrom<Synonym>(s, "synonyms"));
      setError("");
    } catch (e) {
      setError(e instanceof Error ? e.message : "লোড করা যায়নি।");
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const addSynonym = async () => {
    setBusy(true);
    try {
      await apiRequest("POST", "/api/v1/admin/search/synonyms", {
        term: term.trim(),
        synonyms: syns.split(",").map((x) => x.trim()).filter(Boolean),
      });
      setTerm("");
      setSyns("");
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : "যোগ করা যায়নি।");
    } finally {
      setBusy(false);
    }
  };

  const removeSynonym = async (id: string) => {
    setBusy(true);
    try {
      await apiRequest("DELETE", `/api/v1/admin/search/synonyms/${id}`);
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : "মুছা যায়নি।");
    } finally {
      setBusy(false);
    }
  };

  return (
    <section>
      <PageTitle title="Search insight">
        <button className="btn btn-ghost" onClick={() => void load()}>
          Refresh
        </button>
      </PageTitle>
      {error ? <Alert kind="error">{error}</Alert> : null}
      {loading ? (
        <Loading />
      ) : (
        <>
          <h2>ফলাফল পায়নি এমন খোঁজ</h2>
          {zero.length === 0 ? (
            <Empty text="এখনো কোনো zero-result search নেই।" />
          ) : (
            <table className="table">
              <thead>
                <tr>
                  <th>Query</th>
                  <th>কতবার</th>
                  <th>শেষবার</th>
                </tr>
              </thead>
              <tbody>
                {zero.map((z) => (
                  <tr key={z.query}>
                    <td>{z.query}</td>
                    <td>{formatCount(z.hits)}</td>
                    <td>{formatDateTime(z.last_seen)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}

          <h2>বাংলা/Banglish synonym</h2>
          {isAdmin ? (
            <div className="action-row">
              <input
                className="input"
                placeholder="term (যেমন bkash)"
                value={term}
                onChange={(e) => setTerm(e.target.value)}
              />
              <input
                className="input"
                placeholder="synonym, কমা দিয়ে (যেমন বিকাশ)"
                value={syns}
                onChange={(e) => setSyns(e.target.value)}
              />
              <button
                className="btn"
                disabled={busy || !term.trim() || !syns.trim()}
                onClick={() => void addSynonym()}
              >
                যোগ করুন
              </button>
            </div>
          ) : null}
          {synonyms.length === 0 ? (
            <Empty text="কোনো synonym নেই।" />
          ) : (
            <table className="table">
              <thead>
                <tr>
                  <th>Term</th>
                  <th>Synonym</th>
                  {isAdmin ? <th /> : null}
                </tr>
              </thead>
              <tbody>
                {synonyms.map((s) => (
                  <tr key={s.id}>
                    <td>{s.term}</td>
                    <td>{s.synonyms.join(", ")}</td>
                    {isAdmin ? (
                      <td>
                        <button
                          className="btn btn-ghost"
                          disabled={busy}
                          onClick={() => void removeSynonym(s.id)}
                        >
                          মুছুন
                        </button>
                      </td>
                    ) : null}
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </>
      )}
    </section>
  );
}
