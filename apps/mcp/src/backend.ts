// Backend client: public read API + token-authenticated internal API.
// The MCP server holds NO database credentials (REQUIREMENT §12).

export interface BackendConfig {
  baseUrl: string;
  internalToken: string;
  fetchFn?: typeof fetch;
}

export class BackendError extends Error {
  constructor(
    public status: number,
    public code: string,
    message: string,
  ) {
    super(message);
  }
}

export class Backend {
  private fetchFn: typeof fetch;
  constructor(private cfg: BackendConfig) {
    this.fetchFn = cfg.fetchFn ?? fetch;
  }

  private async request(path: string, init: RequestInit = {}): Promise<unknown> {
    const res = await this.fetchFn(`${this.cfg.baseUrl}${path}`, {
      ...init,
      signal: AbortSignal.timeout(30_000),
    });
    const data: unknown = await res.json().catch(() => ({}));
    if (!res.ok) {
      const err = (data as { error?: { code?: string; message?: string } }).error;
      throw new BackendError(res.status, err?.code ?? "unknown",
        err?.message ?? `Backend error ${res.status}`);
    }
    return data;
  }

  private internal(path: string, init: RequestInit = {}): Promise<unknown> {
    return this.request(path, {
      ...init,
      headers: {
        ...(init.headers ?? {}),
        Authorization: `Bearer ${this.cfg.internalToken}`,
      },
    });
  }

  searchPosts(q: string, limit: number): Promise<unknown> {
    return this.request(`/api/v1/search?q=${encodeURIComponent(q)}&limit=${limit}`);
  }
  listPosts(limit: number): Promise<unknown> {
    return this.request(`/api/v1/posts?sort=recent&limit=${limit}`);
  }
  getPost(slug: string): Promise<unknown> {
    return this.request(`/api/v1/posts/${encodeURIComponent(slug)}`);
  }
  listCategories(): Promise<unknown> {
    return this.request(`/api/v1/categories`);
  }
  listTags(): Promise<unknown> {
    return this.request(`/api/v1/tags?limit=50`);
  }
  stats(): Promise<unknown> {
    return this.internal(`/api/v1/internal/stats`);
  }
  publishPost(payload: Record<string, unknown>): Promise<unknown> {
    return this.internal(`/api/v1/internal/posts`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload),
    });
  }
  async uploadImage(bytes: Uint8Array, purpose: string, altText: string): Promise<unknown> {
    const form = new FormData();
    form.set("file", new Blob([bytes as BlobPart]), "upload");
    form.set("purpose", purpose);
    if (altText) form.set("alt_text", altText);
    return this.internal(`/api/v1/internal/media`, { method: "POST", body: form });
  }
}
