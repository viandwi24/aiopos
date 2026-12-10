import { describe, expect, test } from "bun:test";
import { createApiClient } from "./client";

function recorder(status: number, body: unknown) {
  const seen: Request[] = [];
  const fetch = async (req: Request) => {
    seen.push(req.clone());
    return new Response(JSON.stringify(body), {
      status,
      headers: { "content-type": "application/json" },
    });
  };
  return { seen, fetch: fetch as unknown as typeof globalThis.fetch };
}

describe("createApiClient", () => {
  test("posts a typed body to the right path", async () => {
    const r = recorder(200, { results: [] });
    const api = createApiClient("https://api.test/v1", { fetch: r.fetch });
    const { data, error } = await api.POST("/sync/push", { body: { mutations: [] } });
    expect(error).toBeUndefined();
    expect(data?.results).toEqual([]);
    expect(r.seen[0]?.method).toBe("POST");
    expect(r.seen[0]?.url).toBe("https://api.test/v1/sync/push");
    expect(await r.seen[0]?.json()).toEqual({ mutations: [] });
  });

  test("fills path parameters", async () => {
    const r = recorder(200, {});
    const api = createApiClient("https://api.test/v1", { fetch: r.fetch });
    await api.POST("/devices/{device_id}/revoke", {
      params: {
        path: { device_id: "0190a7e0-0000-7000-8000-000000000001" },
        header: { "X-Business-Id": "0190a7e0-0000-7000-8000-0000000000aa" },
      },
    });
    expect(r.seen[0]?.url).toBe("https://api.test/v1/devices/0190a7e0-0000-7000-8000-000000000001/revoke");
  });

  test("a wrong body is a type error", () => {
    const api = createApiClient("https://api.test/v1");
    // @ts-expect-error login needs `login` and `password`
    void (() => api.POST("/auth/login", { body: { login: "x" } }));
    expect(true).toBe(true);
  });
});
