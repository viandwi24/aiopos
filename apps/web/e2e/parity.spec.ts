// PAR-27: every admin and public page of the parity work, against a REAL local API with the seed data
// (apps/api/cmd/seed, docs/qa/seed-spec.md section 10). It is skipped unless PARITY_E2E=1, because the other
// specs of this folder run against fakes. Inputs (environment, never committed): PARITY_LOGIN, PARITY_PASSWORD,
// PARITY_RECEIPT_TOKEN (a receipt link made for a paid Kopi Senja Demo order), PARITY_SHOTS (screenshot folder),
// PARITY_RESULTS (JSON file with one row per page). Run: `PARITY_E2E=1 bunx playwright test e2e/parity.spec.ts`.
import { writeFileSync } from "node:fs";
import { type BrowserContext, expect, type Page, test } from "@playwright/test";

const API = process.env.PUBLIC_API_URL ?? "http://localhost:8080";
const SHOTS = process.env.PARITY_SHOTS ?? "test-results/parity";
const RESULTS = process.env.PARITY_RESULTS ?? `${SHOTS}/results.json`;
const KOPI = "7b8e9e1c-3c06-5fe1-a474-6ecfe63f57e0";
const GROSIR = "f7491efd-7bab-5654-8c65-a8482915bdac";
const BAD = /\bundefined\b|\bNaN\b|\[object Object\]/;

// Route, the business that owns the feature (strict: heading and data are required) and a text from the seed.
// The other business is visited too and must not crash or show bad text (usually a "module off" notice).
interface Page_ {
  path: string;
  home: "kopi" | "grosir" | "both";
  seen?: RegExp;
}
const ADMIN: Page_[] = [
  { path: "/admin", home: "both" },
  { path: "/admin/absensi", home: "kopi" },
  { path: "/admin/absensi/jadwal", home: "kopi", seen: /Dewi/ },
  { path: "/admin/absensi/rekap", home: "kopi" },
  { path: "/admin/akuntansi/integrasi", home: "both" },
  { path: "/admin/komisi", home: "kopi" },
  { path: "/admin/komisi/anggota", home: "kopi", seen: /Dewi/ },
  { path: "/admin/komisi/grup", home: "kopi", seen: /Barista/ },
  { path: "/admin/komisi/pembayaran", home: "kopi" },
  { path: "/admin/langganan", home: "both" },
  { path: "/admin/laporan", home: "both" },
  { path: "/admin/laporan/biaya", home: "grosir" },
  { path: "/admin/laporan/kategori", home: "both" },
  { path: "/admin/laporan/mdr", home: "both" },
  { path: "/admin/laporan/pajak", home: "grosir", seen: /Pajak/ },
  { path: "/admin/laporan/pengunjung", home: "both" },
  { path: "/admin/laporan/poin", home: "kopi" },
  { path: "/admin/laporan/promo", home: "kopi" },
  { path: "/admin/laporan/refund-batal", home: "both" },
  { path: "/admin/loyalti", home: "kopi", seen: /Kopi/ },
  { path: "/admin/nomor-seri", home: "grosir", seen: /LTP-0001/ },
  { path: "/admin/paket", home: "kopi", seen: /Paket Hemat/ },
  { path: "/admin/pembelian/faktur-ai", home: "kopi" },
  { path: "/admin/pembelian/hutang", home: "kopi" },
  { path: "/admin/pembelian/laporan", home: "kopi" },
  { path: "/admin/pembelian/retur", home: "kopi", seen: /PR-0001/ },
  { path: "/admin/pembelian/supplier", home: "kopi" },
  { path: "/admin/pengaturan", home: "both" },
  { path: "/admin/pesan-qr", home: "kopi", seen: /Meja/ },
  { path: "/admin/produk", home: "both" },
  { path: "/admin/produk/label", home: "both" },
  { path: "/admin/profil", home: "both" },
  { path: "/admin/satuan", home: "grosir", seen: /Mie Instan/ },
  { path: "/admin/tipe-harga", home: "grosir", seen: /Reseller/ },
  { path: "/admin/toko-online", home: "kopi" },
  { path: "/admin/ulasan", home: "kopi" },
  { path: "/owner", home: "both" },
];

interface Row {
  halaman: string;
  usaha: string;
  hasil: "lolos" | "gagal";
  catatan: string;
}
const rows: Row[] = [];
test.afterAll(() => {
  writeFileSync(RESULTS, JSON.stringify(rows, null, 2));
});

test.skip(!process.env.PARITY_E2E, "needs the real API and the seed: set PARITY_E2E=1");
test.describe.configure({ mode: "serial" });

let context: BrowserContext;
test.beforeAll(async ({ browser }) => {
  context = await browser.newContext({ viewport: { width: 1280, height: 900 } });
  const res = await context.request.post(`${API}/v1/auth/login`, {
    data: { login: process.env.PARITY_LOGIN, password: process.env.PARITY_PASSWORD },
  });
  expect(res.status()).toBe(204);
});
test.afterAll(async () => {
  await context?.close();
});

/** Opens `path` as the given business and returns what went wrong, as text lines. */
async function visit(
  path: string,
  business: string,
  shot: string,
  signedIn: boolean,
  tolerate409 = true,
  act?: (page: Page, problems: string[]) => Promise<void>,
): Promise<string[]> {
  const page: Page = await context.newPage();
  const problems: string[] = [];
  page.on("console", (m) => {
    if (m.type() === "error") problems.push(`console: ${m.text().slice(0, 160)}`);
  });
  page.on("pageerror", (e) => problems.push(`pageerror: ${e.message.slice(0, 160)}`));
  page.on("response", (r) => {
    if (r.status() === 422 && r.url().includes("/onboarding/events"))
      problems.push(`rejected analytics event: ${r.request().postData()?.slice(0, 200)}`);
    if (r.status() >= 500) problems.push(`HTTP ${r.status()} ${new URL(r.url()).pathname}`);
  });
  if (signedIn)
    await page.addInitScript((id) => {
      if (!sessionStorage.getItem("pos.web.session"))
        sessionStorage.setItem("pos.web.session", JSON.stringify({ businessId: id, csrf: null }));
    }, business);
  const res = await page.goto(path, { waitUntil: "networkidle" });
  if (res?.status() !== 200) problems.push(`HTTP ${res?.status()} on the page`);
  await page.waitForTimeout(500);
  if (page.url().includes("/masuk")) problems.push("redirected to sign-in");
  if (act) await act(page, problems);
  const text = await page.locator("body").innerText();
  const bad = text.match(BAD);
  if (bad) problems.push(`text contains "${bad[0]}"`);
  if (signedIn && (await page.getByRole("heading", { level: 1 }).count()) === 0)
    problems.push("no h1 heading");
  await page.screenshot({ path: `${SHOTS}/${shot}.png`, fullPage: true });
  await page.close();
  // A page of a feature whose module is off asks the API and gets 409 module_not_active; the browser logs that
  // as a console error. The page shows its "module off" state, so it is not counted (noted in docs/qa/e2e-parity.md).
  return problems.filter((x) => !(tolerate409 && /status of 409/.test(x)));
}

async function visitWithSeen(path: string, business: string, shot: string, seen?: RegExp): Promise<string[]> {
  const problems = await visit(path, business, shot, true);
  if (seen) {
    const page = await context.newPage();
    await page.addInitScript((id) => {
      if (!sessionStorage.getItem("pos.web.session"))
        sessionStorage.setItem("pos.web.session", JSON.stringify({ businessId: id, csrf: null }));
    }, business);
    await page.goto(path, { waitUntil: "networkidle" });
    await page.waitForTimeout(500);
    const text = await page.locator("body").innerText();
    if (!seen.test(text)) problems.push(`seed data not visible: ${seen}`);
    await page.close();
  }
  return problems;
}

for (const p of ADMIN) {
  for (const [key, id, name] of [
    ["kopi", KOPI, "Kopi Senja Demo"],
    ["grosir", GROSIR, "Toko Grosir Demo"],
  ] as const) {
    test(`${p.path} (${name})`, async () => {
      const strict = p.home === "both" || p.home === key;
      const slug = `${p.path.replaceAll("/", "_")}__${key}`;
      const problems = strict
        ? await visitWithSeen(p.path, id, slug, p.seen)
        : await visit(p.path, id, slug, true);
      rows.push({
        halaman: p.path,
        usaha: name + (strict ? "" : " (modul mati)"),
        hasil: problems.length ? "gagal" : "lolos",
        catatan: problems.join("; "),
      });
    });
  }
}

test("pelanggan detail", async () => {
  const list = await context.request.get(`${API}/v1/customers?limit=5`, {
    headers: { "X-Business-Id": KOPI },
  });
  const items = ((await list.json()) as { items: { id: string }[] }).items;
  expect(items.length).toBeGreaterThan(0);
  const problems = await visit(`/admin/pelanggan/${items[0]?.id}`, KOPI, "_admin_pelanggan_id__kopi", true);
  rows.push({
    halaman: "/admin/pelanggan/[id]",
    usaha: "Kopi Senja Demo",
    hasil: problems.length ? "gagal" : "lolos",
    catatan: problems.join("; "),
  });
});

test("transfer stok detail", async () => {
  const list = await context.request.get(`${API}/v1/stock/transfers`, {
    headers: { "X-Business-Id": GROSIR },
  });
  const items = list.ok() ? ((await list.json()) as { items: { id: string }[] }).items : [];
  expect(items.length, "seed has a stock transfer in Toko Grosir Demo").toBeGreaterThan(0);
  const problems = await visit(
    `/admin/stok/transfer/${items[0]?.id}`,
    GROSIR,
    "_admin_stok_transfer_id__grosir",
    true,
    true,
    async (page, p) => {
      if (!/Selesai|Diterima|TR-|Transfer/i.test(await page.locator("body").innerText()))
        p.push("transfer detail shows no transfer data");
    },
  );
  rows.push({
    halaman: "/admin/stok/transfer/[id]",
    usaha: "Toko Grosir Demo",
    hasil: problems.length ? "gagal" : "lolos",
    catatan: problems.join("; "),
  });
});

test.describe("public pages", () => {
  test("storefront kopi-kenangan-demo", async () => {
    const problems = await visit("/toko/kopi-kenangan-demo", KOPI, "toko_kopi-kenangan-demo", false);
    const page = await context.newPage();
    await page.goto("/toko/kopi-kenangan-demo", { waitUntil: "networkidle" });
    const text = await page.locator("body").innerText();
    if (!/Kopi/.test(text)) problems.push("no products visible");
    await page.goto("/toko/kopi-kenangan-demo/tautan", { waitUntil: "networkidle" });
    const links = await page.locator("body").innerText();
    if (!/Instagram|WhatsApp/i.test(links)) problems.push("tautan page lacks seeded links");
    if (BAD.test(links)) problems.push("tautan page bad text");
    await page.screenshot({ path: `${SHOTS}/toko_tautan.png`, fullPage: true });
    await page.close();
    rows.push({
      halaman: "/toko/kopi-kenangan-demo (+ /tautan)",
      usaha: "publik",
      hasil: problems.length ? "gagal" : "lolos",
      catatan: problems.join("; "),
    });
  });

  test("receipt link", async () => {
    const token = process.env.PARITY_RECEIPT_TOKEN ?? "";
    const problems = await visit(`/struk/${token}`, KOPI, "struk_token", false);
    const page = await context.newPage();
    await page.goto(`/struk/${token}`, { waitUntil: "networkidle" });
    const text = await page.locator("body").innerText();
    if (!/Kopi Senja Demo/.test(text)) problems.push("business name missing");
    if (!/Total/i.test(text)) problems.push("order total missing");
    await page.close();
    rows.push({
      halaman: "/struk/[token]",
      usaha: "publik",
      hasil: problems.length ? "gagal" : "lolos",
      catatan: problems.join("; "),
    });
  });

  test("QR order", async () => {
    const res = await context.request.get(`${API}/v1/fnb/qr`, { headers: { "X-Business-Id": KOPI } });
    const tables = ((await res.json()) as { tables: { token: string; name: string }[] }).tables;
    expect(tables.length).toBeGreaterThan(0);
    const problems = await visit(`/pesan/${tables[0]?.token}`, KOPI, "pesan_token", false);
    const page = await context.newPage();
    await page.goto(`/pesan/${tables[0]?.token}`, { waitUntil: "networkidle" });
    const text = await page.locator("body").innerText();
    if (!/Kopi/.test(text)) problems.push("menu not visible");
    await page.close();
    rows.push({
      halaman: "/pesan/[token]",
      usaha: "publik",
      hasil: problems.length ? "gagal" : "lolos",
      catatan: problems.join("; "),
    });
  });

  test("storefront order status page renders", async () => {
    const problems = (
      await visit("/pesanan-toko/tokentidakada", KOPI, "pesanan-toko_tokenbad", false)
    ).filter((p) => !/status of 404/.test(p));
    rows.push({
      halaman: "/pesanan-toko/[token] (token tidak dikenal)",
      usaha: "publik",
      hasil: problems.length ? "gagal" : "lolos",
      catatan: problems.join("; "),
    });
  });
});

// ---- Last batch (MDR, commission payouts and tiers, serial gap and import, units, fee flag, map point, accounting
// status, quick-setup rerun). Each opens the page and drives the new section; problems are recorded like above.
function record(halaman: string, usaha: string, problems: string[]) {
  rows.push({ halaman, usaha, hasil: problems.length ? "gagal" : "lolos", catatan: problems.join("; ") });
}
const must = (page: Page, problems: string[], re: RegExp, what: string) =>
  page
    .locator("body")
    .innerText()
    .then((t) => {
      if (!re.test(t)) problems.push(`not visible: ${what}`);
    });

test.describe("last batch", () => {
  test("pengaturan > pembayaran: Tarif MDR", async () => {
    const problems = await visit(
      "/admin/pengaturan",
      KOPI,
      "batch_pengaturan_mdr",
      true,
      true,
      async (page, p) => {
        await page.getByTestId("tab-payments").click();
        await page.waitForTimeout(800);
        await must(page, p, /Tarif MDR/, "Tarif MDR panel");
      },
    );
    record("/admin/pengaturan > Pembayaran > Tarif MDR", "Kopi Senja Demo", problems);
  });

  test("pengaturan > pajak & layanan: Dikenakan pada", async () => {
    const problems = await visit(
      "/admin/pengaturan",
      KOPI,
      "batch_pengaturan_uang",
      true,
      true,
      async (page, p) => {
        await page.getByTestId("tab-money").click();
        await page.waitForTimeout(800);
        await must(page, p, /Dikenakan pada/, "Dikenakan pada");
      },
    );
    record("/admin/pengaturan > Pajak & layanan > Dikenakan pada", "Kopi Senja Demo", problems);
  });

  test("laporan MDR tab", async () => {
    const problems = await visit(
      "/admin/laporan",
      KOPI,
      "batch_laporan_mdr_tab",
      true,
      true,
      async (page, p) => {
        await must(page, p, /Biaya MDR/, "tab Biaya MDR in the reports tabs");
      },
    );
    record("/admin/laporan (tab Biaya MDR)", "Kopi Senja Demo", problems);
  });

  test("komisi: pembayaran tab and tiers", async () => {
    const problems = await visit("/admin/komisi", KOPI, "batch_komisi_tab", true, true, async (page, p) => {
      await must(page, p, /Pembayaran/, "tab Pembayaran");
    });
    problems.push(
      ...(await visit(
        "/admin/komisi/pembayaran",
        KOPI,
        "batch_komisi_pembayaran",
        true,
        true,
        async (page, p) => {
          await must(page, p, /Dewi|Budi|Sari|Eko/, "staff in the payout tab");
        },
      )),
    );
    problems.push(
      ...(await visit("/admin/komisi/grup", KOPI, "batch_komisi_tiers", true, true, async (page, p) => {
        await page.getByRole("button", { name: "Atur", exact: true }).first().click();
        await page.waitForTimeout(800);
        await must(page, p, /Target bertingkat per bulan/, "tier section");
      })),
    );
    record("/admin/komisi (Pembayaran, tiers)", "Kopi Senja Demo", problems);
  });

  test("nomor seri: gap table and import dialog", async () => {
    const problems = await visit(
      "/admin/nomor-seri",
      GROSIR,
      "batch_nomor_seri",
      true,
      true,
      async (page, p) => {
        await must(page, p, /Selisih stok inti dan nomor/, "gap table title");
        if ((await page.getByTestId("imei-gap").count()) === 0) p.push("no imei-gap section");
        await page.getByRole("button", { name: "Impor dari berkas" }).first().click();
        await page.waitForTimeout(500);
        if ((await page.getByTestId("imei-import-file").count()) === 0) p.push("import dialog did not open");
        await must(page, p, /Impor nomor dari berkas/, "import dialog title");
      },
    );
    record("/admin/nomor-seri (gap + import)", "Toko Grosir Demo", problems);
  });

  test("produk sheet: Satuan section and fee flag", async () => {
    const problems = await visit(
      "/admin/produk",
      GROSIR,
      "batch_produk_sheet",
      true,
      true,
      async (page, p) => {
        await page.getByRole("button", { name: /^Ubah/ }).first().click();
        await page.waitForTimeout(1000);
        const more = page.locator("details", { has: page.locator("summary") }).first();
        if (!(await more.evaluate((d: HTMLDetailsElement) => d.open))) await more.locator("summary").click();
        if ((await page.getByTestId("fee-flag").count()) === 0) p.push("fee flag checkbox missing");
        else if (!(await page.getByTestId("fee-flag").isVisible())) p.push("fee flag checkbox hidden");
        await must(page, p, /Kena biaya tambahan bertanda/, "fee flag label");
        await must(page, p, /Satuan/, "Satuan section");
        await must(page, p, /Atur satuan/, "Atur satuan button");
      },
    );
    record("/admin/produk (sheet: Satuan, fee flag)", "Toko Grosir Demo", problems);
  });

  test("toko online: map point settings", async () => {
    const problems = await visit(
      "/admin/toko-online",
      KOPI,
      "batch_toko_online_map",
      true,
      true,
      async (page, p) => {
        await page.getByTestId("storefront-tab-settings").click();
        await page.waitForTimeout(800);
        if ((await page.getByTestId("storefront-map").count()) === 0) p.push("map fieldset missing");
        await must(page, p, /Titik peta toko/, "Titik peta toko");
      },
    );
    record("/admin/toko-online (Titik peta)", "Kopi Senja Demo", problems);
  });

  test("public storefront: photos and Buka di peta", async () => {
    const problems = await visit(
      "/toko/kopi-kenangan-demo",
      KOPI,
      "batch_toko_publik",
      false,
      true,
      async (page, p) => {
        if ((await page.getByTestId("shop-photo").count()) === 0) p.push("no product photo");
        else {
          const ok = await page
            .getByTestId("shop-photo")
            .first()
            .evaluate((i: HTMLImageElement) => i.complete && i.naturalWidth > 0);
          if (!ok) p.push("first product photo failed to load");
        }
        if ((await page.getByTestId("shop-map").count()) === 0) p.push("no 'Buka di peta' link");
        await must(page, p, /Buka di peta/, "Buka di peta");
      },
    );
    record("/toko/kopi-kenangan-demo (foto, peta)", "publik", problems);
  });

  test("akuntansi integrasi: connection status", async () => {
    const problems = await visit(
      "/admin/akuntansi/integrasi",
      GROSIR,
      "batch_integrasi",
      true,
      true,
      async (page, p) => {
        await must(page, p, /Tersambung/, "connection status Tersambung");
      },
    );
    record("/admin/akuntansi/integrasi (status sambungan)", "Toko Grosir Demo", problems);
  });

  test("quick setup rerun removes nothing", async () => {
    const snap = async () => {
      const get = async (path: string) => {
        const r = await context.request.get(`${API}${path}`, { headers: { "X-Business-Id": KOPI } });
        return r.ok() ? JSON.stringify(await r.json()) : `HTTP ${r.status()}`;
      };
      const mods = JSON.parse(await get("/v1/modules")) as {
        items?: { key: string; active?: boolean; enabled?: boolean }[];
      };
      const products = JSON.parse(await get("/v1/products?limit=200")) as { items: { id: string }[] };
      const cats = JSON.parse(await get("/v1/categories")) as { items?: { id: string }[] };
      return {
        modules: (mods.items ?? [])
          .filter((x) => x.active ?? x.enabled)
          .map((x) => x.key)
          .sort(),
        products: products.items.map((x) => x.id).sort(),
        categories: (cats.items ?? []).map((x) => x.id).sort(),
      };
    };
    const before = await snap();
    const problems = await visit(
      "/admin/atur-cepat",
      KOPI,
      "batch_atur_cepat",
      true,
      true,
      async (page, p) => {
        await expect(page.getByTestId("setup-step")).toBeVisible();
        await page
          .getByRole("radio", { name: /Kafe|Kopi/ })
          .first()
          .check({ force: true });
        for (let i = 0; i < 6; i++) {
          const btn = page.getByRole("button", { name: "Lanjut" });
          if (!(await btn.isVisible().catch(() => false))) break;
          await btn.click();
          await page.waitForTimeout(300);
        }
        const apply = page.getByRole("button", { name: "Terapkan" });
        if (!(await apply.isVisible().catch(() => false))) {
          p.push("could not reach the summary step");
          return;
        }
        await apply.click();
        await expect(page.getByTestId("setup-done")).toBeVisible({ timeout: 20_000 });
      },
    );
    const after = await snap();
    for (const k of ["modules", "products", "categories"] as const)
      for (const id of before[k]) if (!after[k].includes(id)) problems.push(`rerun removed ${k}: ${id}`);
    if (before.products.length === 0) problems.push("snapshot saw no products (check the snapshot call)");
    record("/admin/atur-cepat (jalan ulang)", "Kopi Senja Demo", problems);
  });
});

test("no page failed", () => {
  // Pages record their problems instead of throwing, so one broken page does not hide the rest.
  expect(rows.filter((r) => r.hasil === "gagal")).toEqual([]);
});
