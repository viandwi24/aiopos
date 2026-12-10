// Product photos on the cashier (PAR-01). A read-only asset, not a transaction: the thumbnail is fetched once with the
// device token, kept in the Cache API (never in the core IndexedDB store) and shown from an object URL. Offline or
// unreadable: null, and the tile looks as it did before photos existed. Network code lives in src/lib/api.

export interface ImageLoader {
  /** An object URL of the thumbnail, or null (offline, gone, no cache support). */
  thumbUrl(fileId: string): Promise<string | null>;
}

export interface ImageLoaderOptions {
  baseUrl: string;
  readToken: () => Promise<string | undefined>;
  /** Injected for tests; the default is the global fetch. */
  fetch?: (request: Request) => Promise<Response>;
  /** Defaults to the global Cache API; absent (old webview, tests): every call goes to the network. */
  caches?: CacheStorage;
  timeoutMs?: number;
}

export const IMAGE_CACHE = "pos-product-images-v1";

export function makeImageLoader(options: ImageLoaderOptions): ImageLoader {
  const send = options.fetch ?? ((req: Request) => globalThis.fetch(req));
  const store = options.caches ?? (typeof caches === "undefined" ? undefined : caches);
  const timeoutMs = options.timeoutMs ?? 10_000;
  const urls = new Map<string, Promise<string | null>>();

  async function load(fileId: string): Promise<string | null> {
    // The key is the thumbnail's own URL without the device: a file's bytes never change, so one entry serves all.
    const key = new Request(`${options.baseUrl}/files/${encodeURIComponent(fileId)}/thumb`);
    try {
      const cache = store ? await store.open(IMAGE_CACHE) : undefined;
      let res = cache ? await cache.match(key) : undefined;
      if (!res) {
        const token = await options.readToken();
        if (!token) return null;
        const req = new Request(key, { headers: { Authorization: `Bearer ${token}` } });
        const stop = new AbortController();
        const timer = setTimeout(() => stop.abort(), timeoutMs);
        try {
          res = await send(new Request(req, { signal: stop.signal }));
        } finally {
          clearTimeout(timer);
        }
        if (!res.ok) return null;
        if (cache) await cache.put(key, res.clone());
      }
      return URL.createObjectURL(await res.blob());
    } catch {
      return null;
    }
  }

  return {
    thumbUrl(fileId) {
      let p = urls.get(fileId);
      if (!p) {
        p = load(fileId);
        urls.set(fileId, p);
        void p.then((u) => {
          if (u === null) urls.delete(fileId); // try again next time (back online)
        });
      }
      return p;
    },
  };
}
