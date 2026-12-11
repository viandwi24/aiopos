import { expect, type Page, type Route } from "@playwright/test";
import { makePhc } from "../src/lib/cashier/pin/make";

// A paired tablet against a fake API, shared by the sync and one-tab specs. The PINs are FAKE and exist only in e2e tests;
// the hashes are made with the same settings the server uses for staff PINs (argon2id m=8192, t=2, p=1).
export const uuid = (n: number) => `0193a6f2-9100-7000-8000-${String(n).padStart(12, "0")}`;
export const API = "http://localhost:8080/v1";
export const CORS = {
  "access-control-allow-origin": "*",
  "access-control-allow-headers": "authorization, content-type, idempotency-key",
  "access-control-allow-methods": "GET, POST, OPTIONS",
  "access-control-expose-headers": "Retry-After",
};
export const TOKEN = "pdv_fake_token_for_the_test";
export const PAIRED = {
  device_id: uuid(1),
  device_code: "K2",
  device_token: TOKEN,
  business_id: uuid(2),
  outlet_id: uuid(3),
  cash_drawer_id: uuid(4),
  outlet_code: "KMG",
};

export const SARI = uuid(31);
export const DEWI = uuid(32);
const staff = (id: string, name: string, pin: string, role: string) => ({
  seq: 1,
  entity: "staff",
  entity_id: id,
  op: "upsert",
  data: {
    id,
    display_name: name,
    role,
    pin_hash: makePhc(pin),
    pin_length: pin.length,
    pin_updated_at: "2026-12-09T03:10:00Z",
    permissions: ["order.create"],
    discount_limit_bp: 0,
  },
});

const product = (n: number, name: string, price: number) => ({
  seq: 2,
  entity: "product",
  entity_id: uuid(20 + n),
  op: "upsert",
  data: {
    id: uuid(20 + n),
    name,
    category_id: uuid(11),
    kind: "item",
    track_stock: false,
    tax_exempt: false,
    variants: [
      { id: uuid(40 + n), name: "", is_default: true, sku: `P-${n}`, barcode: null, price, archived: false },
    ],
    modifier_group_ids: [],
    archived: false,
  },
});

/** The "settings" entity the way the server sends it (apps/api platform.DeviceSettings). */
export const settingsChange = (taxRateBp: number, seq = 3) => ({
  seq,
  entity: "settings",
  entity_id: PAIRED.business_id,
  op: "upsert",
  data: {
    id: PAIRED.business_id,
    timezone: "Asia/Jakarta",
    currency: "IDR",
    tax_rate_bp: taxRateBp,
    tax_inclusive: false,
    tax_includes_service: false,
    service_charge_bp: 0,
    service_order_types: [],
    rounding_mode: "none",
    rounding_unit: 1,
    order_types_enabled: true,
    shift_required: true,
    blind_close: false,
    auto_lock_minutes: 10,
    receipt: {
      business_name: "Kopi Senja",
      outlet_name: "Senja Pusat",
      address: null,
      footer: "",
      auto_print: true,
    },
  },
});

export const SNAPSHOT = [
  product(2, "Americano", 18_000),
  product(3, "Roti Bakar", 20_000),
  {
    seq: 1,
    entity: "category",
    entity_id: uuid(11),
    op: "upsert",
    data: { id: uuid(11), name: "Makanan", sort: 1, archived: false },
  },
  {
    seq: 2,
    entity: "product",
    entity_id: uuid(21),
    op: "upsert",
    data: {
      id: uuid(21),
      name: "Nasi Goreng",
      category_id: uuid(11),
      kind: "item",
      track_stock: false,
      tax_exempt: false,
      variants: [
        {
          id: uuid(41),
          name: "",
          is_default: true,
          sku: "NG-1",
          barcode: null,
          price: 25000,
          archived: false,
        },
      ],
      modifier_group_ids: [],
      archived: false,
    },
  },
  staff(SARI, "Sari", "4821", "cashier"),
  staff(DEWI, "Dewi", "135790", "manager"),
];

interface Pushed {
  auth: string | undefined;
  mutations: Array<{ mutation_id: string; type: string; actor_id: string; payload: Record<string, unknown> }>;
}

/** A dynamic QRIS bill of the fake server (CORE-17, CORE-38): the QR dies `qrTtlMs` after it is made or renewed. */
export interface FakeIntent {
  id: string;
  order_id: string;
  method_code: string;
  amount: number;
  status: "pending" | "captured" | "expired" | "cancelled" | "failed";
  qr_payload: string;
  expires_at: string;
  qr_expires_at: string | null;
  captured_amount: number | null;
}

export interface Server {
  /** QRIS bills by id, and how often each was asked for a new QR. */
  intents: Map<string, FakeIntent>;
  renews: number;
  /** Creating a bill is refused with this problem (e.g. 422 `payment_account_not_ready`). */
  createFail: { status: number; code: string } | null;
  /** How long a made or renewed QR lives; `null` is a provider whose QR lives as long as the bill. */
  qrTtlMs: number | null;
  /** The customer pays: the bill is captured (a payment made with an older QR still counts). */
  pay(id: string): void;
  pushed: Pushed[];
  /** The next pushes answer 503 (the server is down), this many times. */
  pushDown: number;
  /** What the server holds: order ids applied once, however often they arrive. */
  applied: Set<string>;
  /** What the next pull answers. */
  pull: { changes: unknown[]; status: number };
  /** The tax rate in the next snapshot; `null` is a server that sends no settings at all. A test can change it. */
  taxRateBp: number | null;
  /** How many snapshots were downloaded. */
  bootstraps: number;
}

export async function fakeServer(
  page: Pick<Page, "route">,
  options: { bootstrapStatus?: number; taxRateBp?: number | null; qris?: boolean } = {},
): Promise<Server> {
  const server: Server = {
    intents: new Map(),
    renews: 0,
    createFail: null,
    qrTtlMs: null,
    pay(id) {
      const i = server.intents.get(id);
      if (i) {
        i.status = "captured";
        i.captured_amount = i.amount;
      }
    },
    pushed: [],
    pushDown: 0,
    applied: new Set(),
    pull: { changes: [], status: 200 },
    taxRateBp: options.taxRateBp === undefined ? 0 : options.taxRateBp, // the default is tax 0 (#142)
    bootstraps: 0,
  };
  const reply = (route: Route, status: number, body: unknown) =>
    route.fulfill({ status, contentType: "application/json", headers: CORS, body: JSON.stringify(body) });

  await page.route(`${API}/**`, async (route) => {
    const req = route.request();
    if (req.method() === "OPTIONS") return route.fulfill({ status: 204, headers: CORS });
    const path = new URL(req.url()).pathname;
    if (path.endsWith("/devices/pair")) return reply(route, 201, PAIRED);
    if (path.endsWith("/sync/bootstrap")) {
      if (options.bootstrapStatus) return reply(route, options.bootstrapStatus, { title: "unauthorized" });
      server.bootstraps++;
      const settings = server.taxRateBp === null ? [] : [settingsChange(server.taxRateBp)];
      const qris = options.qris
        ? [
            {
              seq: 4,
              entity: "payment_method",
              entity_id: uuid(61),
              op: "upsert",
              data: { id: uuid(61), code: "cash", name: "Tunai", kind: "cash", sort: 0 },
            },
            {
              seq: 4,
              entity: "payment_method",
              entity_id: uuid(60),
              op: "upsert",
              data: { id: uuid(60), code: "qris", name: "QRIS", kind: "qris", sort: 5 },
            },
          ]
        : [];
      return reply(route, 200, {
        entities: [...SNAPSHOT, ...settings, ...qris],
        next_page_token: null,
        cursor: 4,
      });
    }
    if (path.endsWith("/sync/pull")) {
      if (server.pull.status !== 200) return reply(route, server.pull.status, { title: "unauthorized" });
      const changes = server.pull.changes;
      server.pull.changes = [];
      return reply(route, 200, {
        changes,
        cursor: 5,
        has_more: false,
        server_time: new Date().toISOString(),
      });
    }
    if (path.includes("/payment-intents")) {
      const qrAt = () =>
        server.qrTtlMs === null ? null : new Date(Date.now() + server.qrTtlMs).toISOString();
      if (req.method() === "POST" && path.endsWith("/payment-intents")) {
        if (server.createFail)
          return reply(route, server.createFail.status, { code: server.createFail.code, title: "x" });
        const b = req.postDataJSON() as Omit<FakeIntent, "status">;
        const made: FakeIntent = {
          id: b.id,
          order_id: b.order_id,
          method_code: b.method_code,
          amount: b.amount,
          status: "pending",
          qr_payload: `00020101021226QR${b.id.slice(-4)}${server.intents.size}`,
          expires_at: new Date(Date.now() + 15 * 60_000).toISOString(),
          qr_expires_at: qrAt(),
          captured_amount: null,
        };
        server.intents.set(made.id, made);
        return reply(route, 201, made);
      }
      const id = path.split("/payment-intents/")[1]?.split("/")[0] ?? "";
      const found = server.intents.get(id);
      if (!found) return reply(route, 404, { title: "not_found" });
      if (path.endsWith("/renew-qr")) {
        if (found.status !== "pending") return reply(route, 409, { code: "qr_not_renewable" });
        server.renews++;
        found.qr_payload = `${found.qr_payload.split("#")[0]}#${server.renews}`;
        found.qr_expires_at = qrAt();
        return reply(route, 200, found);
      }
      if (path.endsWith("/cancel") && found.status === "pending") found.status = "cancelled";
      return reply(route, 200, found);
    }
    if (path.endsWith("/sync/push")) {
      const body = req.postDataJSON() as { mutations: Pushed["mutations"] };
      server.pushed.push({ auth: req.headers().authorization, mutations: body.mutations });
      if (server.pushDown > 0) {
        server.pushDown--;
        return reply(route, 503, { title: "down" });
      }
      // Like the server of #109: order.complete and receipt.link (CORE-22) are known; shift.open waits for #27.
      const results = body.mutations.map((m) => {
        if (m.type === "receipt.link") return { mutation_id: m.mutation_id, result: "applied" };
        if (m.type !== "order.complete")
          return { mutation_id: m.mutation_id, result: "rejected", code: "unsupported_type" };
        const order = (m.payload.order as { id: string }).id;
        const again = server.applied.has(order);
        server.applied.add(order);
        return { mutation_id: m.mutation_id, result: again ? "duplicate" : "applied" };
      });
      return reply(route, 200, { server_time: new Date().toISOString(), results });
    }
    return reply(route, 404, {});
  });
  return server;
}

export async function pair(page: Page) {
  await page.goto("/pasang");
  for (const d of "482913") await page.locator(`[data-key="${d}"]`).click();
  await page.getByTestId("device-name").fill("Tablet depan");
  await page.getByRole("button", { name: "Pasang", exact: true }).click();
  await expect(page).toHaveURL(/\/kasir$/);
}

export const staffBtn = (page: Page, name: string) => page.getByTestId("pin-staff").filter({ hasText: name });
export async function pin(page: Page, digits: string) {
  for (const d of digits) await page.locator(`[data-slot="numpad"] [data-key="${d}"]`).click();
}
export const ping = (page: Page) => page.evaluate(() => window.dispatchEvent(new Event("online")));

export async function sell(page: Page) {
  await staffBtn(page, "Sari").click();
  await pin(page, "4821");
  await page.getByRole("button", { name: /^Nasi Goreng/ }).click();
  await page.getByTestId("pay").click();
  // Wait for whichever comes first: the shift dialog (a fresh shift) or the amount screen (shift already open).
  await page.getByTestId("opening-cash").or(page.getByTestId("pay-total")).first().waitFor();
  if (await page.getByTestId("opening-cash").isVisible()) {
    for (const d of "200000") await page.locator(`[data-slot="numpad"] [data-key="${d}"]`).click();
    await page.locator('[data-key="submit"]').click();
  }
  await page.getByTestId("quick-exact").click();
  await expect(page.getByTestId("paid-total")).toBeVisible();
}

export const completes = (server: Server) =>
  server.pushed.flatMap((p) => p.mutations).filter((m) => m.type === "order.complete");
