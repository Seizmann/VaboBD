import { useCallback, useEffect, useRef, useState } from "react";

export interface AsyncState<T> {
  data: T | null;
  error: string | null;
  loading: boolean;
  reload: () => Promise<void>;
}

/** Load async data on mount / when the loader identity changes. Keeps the
 *  previous data visible while reloading so action refreshes don't flicker. */
export function useAsync<T>(loader: () => Promise<T>): AsyncState<T> {
  const [data, setData] = useState<T | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const seq = useRef(0);

  const reload = useCallback(async () => {
    const mine = ++seq.current;
    setLoading(true);
    try {
      const result = await loader();
      if (seq.current !== mine) return;
      setData(result);
      setError(null);
    } catch (e) {
      if (seq.current !== mine) return;
      setError(e instanceof Error ? e.message : "কিছু একটা ভুল হয়েছে।");
    } finally {
      if (seq.current === mine) setLoading(false);
    }
  }, [loader]);

  useEffect(() => {
    void reload();
  }, [reload]);

  return { data, error, loading, reload };
}

export interface PagedState<T> {
  items: T[] | null;
  error: string | null;
  loading: boolean;
  loadingMore: boolean;
  nextCursor: string | null;
  reload: () => Promise<void>;
  loadMore: () => Promise<void>;
}

/** Cursor-paged list (backend admin lists: ?limit=&cursor=, {next_cursor}). */
export function usePagedList<T extends { id: string }>(
  loader: (cursor: string | null) => Promise<{ items: T[]; nextCursor: string | null }>,
): PagedState<T> {
  const [items, setItems] = useState<T[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadingMore, setLoadingMore] = useState(false);
  const [nextCursor, setNextCursor] = useState<string | null>(null);
  const seq = useRef(0);

  const reload = useCallback(async () => {
    const mine = ++seq.current;
    setLoading(true);
    try {
      const page = await loader(null);
      if (seq.current !== mine) return;
      setItems(page.items);
      setNextCursor(page.nextCursor);
      setError(null);
    } catch (e) {
      if (seq.current !== mine) return;
      setError(e instanceof Error ? e.message : "কিছু একটা ভুল হয়েছে।");
    } finally {
      if (seq.current === mine) setLoading(false);
    }
  }, [loader]);

  useEffect(() => {
    void reload();
  }, [reload]);

  const loadMore = useCallback(async () => {
    if (!nextCursor || loadingMore) return;
    const mine = seq.current;
    setLoadingMore(true);
    try {
      const page = await loader(nextCursor);
      if (seq.current !== mine) return;
      setItems((prev) => {
        const seen = new Set((prev ?? []).map((i) => i.id));
        return [...(prev ?? []), ...page.items.filter((i) => !seen.has(i.id))];
      });
      setNextCursor(page.nextCursor);
      setError(null);
    } catch (e) {
      if (seq.current !== mine) return;
      setError(e instanceof Error ? e.message : "কিছু একটা ভুল হয়েছে।");
    } finally {
      setLoadingMore(false);
    }
  }, [loader, nextCursor, loadingMore]);

  return { items, error, loading, loadingMore, nextCursor, reload, loadMore };
}
