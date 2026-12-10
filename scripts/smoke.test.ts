import { afterAll, beforeAll, describe, expect, test } from "bun:test";
import { join } from "node:path";

// deploy/staging/smoke.sh dijalankan terhadap server palsu: jalur OK, tiap jalur GAGAL, dan bukti
// bahwa skrip hanya mengirim GET dan OPTIONS.
const script = join(import.meta.dir, "..", "deploy", "staging", "smoke.sh");
const SHA = "0123456789abcdef0123456789abcdef01234567";

type Mode = {
  healthCode: number;
  commit: string;
  allowAdmin: boolean;
  allowAll: boolean;
  routeCode: number;
  adminHasAsset: boolean;
};
const good = (): Mode => ({
  healthCode: 200,
  commit: SHA,
  allowAdmin: true,
  allowAll: false,
  routeCode: 401,
  adminHasAsset: true,
});
let mode = good();
const methods = new Set<string>();
let api: ReturnType<typeof Bun.serve>;
let admin: ReturnType<typeof Bun.serve>;
let kasir: ReturnType<typeof Bun.serve>;

const html = `<!doctype html><html><head><link href="./app.js" rel="modulepreload"><link href="/s.css" rel="stylesheet"></head><body><a href="/halaman-rute">rute</a></body></html>`;

function web(isAdmin: boolean) {
  return Bun.serve({
    port: 0,
    fetch(req) {
      methods.add(req.method);
      const p = new URL(req.url).pathname;
      if (p === "/") return new Response(html, { headers: { "content-type": "text/html" } });
      if (p === "/app.js") {
        if (isAdmin && !mode.adminHasAsset)
          return new Response(html, { headers: { "content-type": "text/html" } });
        return new Response("export {}", { headers: { "content-type": "text/javascript" } });
      }
      if (p === "/s.css") return new Response("a{}", { headers: { "content-type": "text/css" } });
      return new Response("tidak ada", { status: 404 });
    },
  });
}

beforeAll(() => {
  admin = web(true);
  kasir = web(false);
  api = Bun.serve({
    port: 0,
    fetch(req) {
      methods.add(req.method);
      const url = new URL(req.url);
      if (url.pathname === "/health")
        return Response.json(
          { status: "ok", version: "staging", commit: mode.commit },
          { status: mode.healthCode },
        );
      if (url.pathname.startsWith("/v1/public/") && req.method === "GET")
        return new Response("tidak ada", { status: 404 });
      if (url.pathname.startsWith("/v1/")) {
        if (req.method === "OPTIONS") {
          const origin = req.headers.get("origin") ?? "";
          const allowed =
            mode.allowAll ||
            origin === `http://localhost:${kasir.port}` ||
            (mode.allowAdmin && origin === `http://localhost:${admin.port}`);
          if (!allowed) return new Response("tidak ada", { status: 404 });
          return new Response(null, {
            status: 204,
            headers: {
              "access-control-allow-origin": origin,
              "access-control-allow-credentials": "true",
              "access-control-allow-headers": "Content-Type, Authorization, X-Business-Id",
            },
          });
        }
        return new Response("{}", { status: mode.routeCode });
      }
      return new Response("tidak ada", { status: 404 });
    },
  });
});
afterAll(() => {
  api.stop(true);
  admin.stop(true);
  kasir.stop(true);
});

async function run(extra: Record<string, string> = {}) {
  const p = Bun.spawn(["sh", script], {
    env: {
      PATH: process.env.PATH ?? "",
      TMPDIR: process.env.TMPDIR ?? "/tmp",
      API_URL: `http://localhost:${api.port}`,
      ADMIN_URL: `http://localhost:${admin.port}`,
      KASIR_URL: `http://localhost:${kasir.port}`,
      EXPECT_COMMIT: SHA,
      ...extra,
    },
    stdout: "pipe",
    stderr: "pipe",
  });
  const [out, code] = await Promise.all([new Response(p.stdout).text(), p.exited]);
  return { out, code };
}

describe("deploy/staging/smoke.sh", () => {
  test("semua baik: keluar 0, hanya GET dan OPTIONS, tautan <a> bukan aset", async () => {
    mode = good();
    methods.clear();
    const r = await run();
    expect(r.out).toContain("0 GAGAL");
    expect(r.code).toBe(0);
    expect([...methods].sort()).toEqual(["GET", "OPTIONS"]);
    expect(r.out).not.toContain("halaman-rute");
  });
  test("commit berbeda dari main", async () => {
    mode = { ...good(), commit: "f".repeat(40) };
    const r = await run();
    expect(r.code).toBe(1);
    expect(r.out).toContain("berbeda dari main");
  });
  test("tanpa commit main yang bisa dibaca hanya memperingatkan", async () => {
    mode = good();
    const r = await run({ EXPECT_COMMIT: "", SKIP_COMMIT: "1" });
    expect(r.code).toBe(0);
    expect(r.out).toContain("dilewati");
  });
  test("/health bukan 200", async () => {
    mode = { ...good(), healthCode: 503 };
    const r = await run();
    expect(r.code).toBe(1);
    expect(r.out).toContain("/health menjawab 503");
  });
  test("origin admin belum diizinkan CORS", async () => {
    mode = { ...good(), allowAdmin: false };
    const r = await run();
    expect(r.code).toBe(1);
    expect(r.out).toContain("origin admin: preflight 404");
  });
  test("origin asing diizinkan CORS", async () => {
    mode = { ...good(), allowAll: true };
    const r = await run();
    expect(r.code).toBe(1);
    expect(r.out).toContain("origin asing mendapat");
  });
  test("aset hilang yang ditutup fallback HTML", async () => {
    mode = { ...good(), adminHasAsset: false };
    const r = await run();
    expect(r.code).toBe(1);
    expect(r.out).toContain("bertipe HTML");
  });
  test("rute /v1 terbuka tanpa token", async () => {
    mode = { ...good(), routeCode: 200 };
    const r = await run();
    expect(r.code).toBe(1);
    expect(r.out).toContain("harap 401");
  });
  test("API mati: gagal, bukan menggantung", async () => {
    mode = good();
    const r = await run({ API_URL: "http://localhost:1" });
    expect(r.code).toBe(1);
    expect(r.out).toContain("/health menjawab 000");
  });
});
