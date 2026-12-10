import { describe, expect, test } from "bun:test";
import { makeImageLoader } from "./images";

function fakeCaches() {
  const map = new Map<string, Response>();
  const cache = {
    match: async (r: Request) => map.get(r.url)?.clone(),
    put: async (r: Request, res: Response) => void map.set(r.url, res),
  };
  return { map, caches: { open: async () => cache } as unknown as CacheStorage };
}

(URL as unknown as { createObjectURL: (b: Blob) => string }).createObjectURL = () => "blob:test";

describe("makeImageLoader", () => {
  test("fetches once with the device token, then serves from the cache", async () => {
    const { map, caches } = fakeCaches();
    let calls = 0;
    let auth = "";
    const fetchImpl = async (req: Request) => {
      calls++;
      auth = req.headers.get("Authorization") ?? "";
      return new Response("PNG", { status: 200, headers: { "Content-Type": "image/png" } });
    };
    const a = makeImageLoader({
      baseUrl: "http://api/v1",
      readToken: async () => "tok",
      fetch: fetchImpl,
      caches,
    });
    expect(await a.thumbUrl("f1")).toBe("blob:test");
    expect(auth).toBe("Bearer tok");
    expect(map.size).toBe(1);
    // A fresh loader (a new page load) and no network: the cached copy is enough.
    const b = makeImageLoader({
      baseUrl: "http://api/v1",
      readToken: async () => "tok",
      fetch: async () => {
        throw new Error("offline");
      },
      caches,
    });
    expect(await b.thumbUrl("f1")).toBe("blob:test");
    expect(calls).toBe(1);
  });

  test("offline without a cached copy is null, and is tried again later", async () => {
    const { caches } = fakeCaches();
    let online = false;
    const fetchImpl = async () => {
      if (!online) throw new Error("offline");
      return new Response("PNG", { status: 200 });
    };
    const l = makeImageLoader({
      baseUrl: "http://api/v1",
      readToken: async () => "tok",
      fetch: fetchImpl,
      caches,
    });
    expect(await l.thumbUrl("f2")).toBeNull();
    online = true;
    expect(await l.thumbUrl("f2")).toBe("blob:test");
  });

  test("no token, or a refusal, is null", async () => {
    const { caches } = fakeCaches();
    expect(
      await makeImageLoader({ baseUrl: "http://api/v1", readToken: async () => undefined, caches }).thumbUrl(
        "f3",
      ),
    ).toBeNull();
    const l = makeImageLoader({
      baseUrl: "http://api/v1",
      readToken: async () => "t",
      fetch: async () => new Response("", { status: 404 }),
      caches,
    });
    expect(await l.thumbUrl("f4")).toBeNull();
  });
});
