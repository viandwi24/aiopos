// An in-memory stand-in for the catalog and sign-in API (docs/architecture/openapi.yaml, tag catalog), enough to
// drive the admin screen in a browser without a server. It keeps the rules the screen relies on:
// If-Match on changes, `sku_taken`, `last_active_variant`, include_archived and exact SKU search.
import type { Page, Route } from "@playwright/test";

export const API = "http://localhost:8080/v1";
export const BUSINESS = "11111111-1111-4111-8111-111111111111";
export const BUSINESS_2 = "22222222-2222-4222-8222-222222222222";
/** A made-up account for the fake; it is not a real credential. */
export const ACCOUNT = { login: "rani@kopisenja.test", password: "password-palsu-uji", name: "Rani" };

interface Variant {
  id: string;
  name: string;
  is_default: boolean;
  sku: string;
  barcode: string | null;
  price: number;
  cost: number | null;
  archived: boolean;
}
interface Product {
  id: string;
  name: string;
  category_id: string | null;
  kind: "item" | "service";
  track_stock: boolean;
  tax_exempt: boolean;
  variants: Variant[];
  modifier_group_ids: string[];
  archived: boolean;
  updated_at: string;
}
interface Category {
  id: string;
  name: string;
  sort: number;
  archived: boolean;
}

export const OUTLET = "44444444-4444-4444-8444-444444444444";
export const OUTLET_2 = "55555555-5555-4555-8555-555555555555";

export interface FakeDevice {
  id: string;
  code: string;
  name: string;
  role: "cashier";
  platform: "web";
  app_version: string | null;
  outlet_id: string;
  paired_at: string;
  last_seen_at: string | null;
  last_push_at: string | null;
  last_pull_at: string | null;
  idle: boolean;
  replaced_by_device_id: string | null;
  pending_mutations: number;
  status: "active" | "revoked";
  revoked_at: string | null;
}

export interface Seen {
  method: string;
  path: string;
  body: unknown;
  headers: Record<string, string>;
}

export class FakeCatalogApi {
  products: Product[] = [];
  categories: Category[] = [];
  seen: Seen[] = [];
  private version = new Map<string, number>();
  private counter = 0;
  /** Make the next change fail with this problem, once. */
  failNext: { status: number; code: string } | null = null;
  /** Who the cookie says is signed in. Tests that sign in through the screen start with false. */
  signedIn = true;
  businesses: { id: string; name: string; role: string }[] = [
    { id: BUSINESS, name: "Kopi Senja", role: "owner" },
  ];
  /** Wrong passwords seen, and the count at which the account is locked (429). */
  wrongPasswords = 0;
  lockAfter = 5;
  outlets = [{ id: OUTLET, name: "Kemang", code: "KMG" }];
  devices: FakeDevice[] = [];
  /** `idle_after_days` of the device list (the server's DEVICE_IDLE_DAYS). */
  idleAfterDays = 3;
  /** Milliseconds the device list takes, by outlet id ("" for all outlets). */
  listDelayMs: Record<string, number> = {};
  /** The next pairing code; each call hands out one and moves on. */
  pairingCode = "482913";
  /** Minutes a new pairing code lives (the server says 10). */
  codeMinutes = 10;
  /** Milliseconds the single-product read takes, like a slow network on staging. */
  readDelayMs = 0;
  /** Let this many changes succeed before `failNext` hits. */
  failAfter = 0;

  addProduct(
    name: string,
    price: number,
    extra: Partial<Product> = {},
    sku = `AUTO-${++this.counter}`,
  ): Product {
    const product: Product = {
      id: crypto.randomUUID(),
      name,
      category_id: null,
      kind: "item",
      track_stock: true,
      tax_exempt: false,
      variants: [
        {
          id: crypto.randomUUID(),
          name: "Biasa",
          is_default: true,
          sku,
          barcode: null,
          price,
          cost: null,
          archived: false,
        },
      ],
      modifier_group_ids: [],
      archived: false,
      updated_at: "2026-12-08T00:00:00Z",
      ...extra,
    };
    this.products.push(product);
    this.version.set(product.id, 1);
    return product;
  }

  addDevice(extra: Partial<FakeDevice> = {}): FakeDevice {
    const n = this.devices.length + 1;
    const device: FakeDevice = {
      id: crypto.randomUUID(),
      code: `K${n}`,
      name: `Tablet ${n}`,
      role: "cashier",
      platform: "web",
      app_version: "0.1.0",
      outlet_id: OUTLET,
      paired_at: new Date().toISOString(),
      last_seen_at: null,
      last_push_at: null,
      last_pull_at: null,
      idle: false,
      replaced_by_device_id: null,
      pending_mutations: 0,
      status: "active",
      revoked_at: null,
      ...extra,
    };
    this.devices.unshift(device);
    return device;
  }

  addCategory(name: string): Category {
    const category = { id: crypto.randomUUID(), name, sort: this.categories.length, archived: false };
    this.categories.push(category);
    return category;
  }

  async install(page: Page): Promise<void> {
    await page.route(`${API}/**`, (route) => this.handle(route));
  }

  private etag(id: string): string {
    return `"${id}-${this.version.get(id) ?? 0}"`;
  }

  private bump(id: string) {
    this.version.set(id, (this.version.get(id) ?? 0) + 1);
  }

  /** Like the server (httpx/idempotency.go): an answer is kept per Idempotency-Key, 5xx, 401, 403 and 429 excepted. */
  private kept = new Map<string, { print: string; status: number; body: unknown }>();
  private capture: { status: number; body: unknown } | null = null;

  /**
   * Runs one create. A key that was answered before gets the same answer again, or 422 `idempotency_key_reused` when
   * the body is not the same. That is why a form must use a new key after a refusal that the server keeps.
   */
  protected async once(
    route: Route,
    headers: Record<string, string>,
    body: unknown,
    run: () => Promise<void>,
  ): Promise<void> {
    const key = headers["idempotency-key"];
    if (!key) return run();
    const print = JSON.stringify(body);
    const earlier = this.kept.get(key);
    if (earlier) {
      if (earlier.print !== print) return this.problem(route, 422, "idempotency_key_reused");
      return this.send(route, earlier.status, earlier.body);
    }
    this.capture = { status: 0, body: null };
    try {
      await run();
    } finally {
      const { status, body: answer } = this.capture;
      this.capture = null;
      const dropped = status === 0 || status >= 500 || status === 401 || status === 403 || status === 429;
      if (!dropped) this.kept.set(key, { print, status, body: answer });
    }
  }

  protected reply(route: Route, status: number, body: unknown, headers: Record<string, string> = {}) {
    if (this.capture) this.capture = { status, body };
    return this.send(route, status, body, headers);
  }

  private send(route: Route, status: number, body: unknown, headers: Record<string, string> = {}) {
    const origin = route.request().headers().origin ?? "*";
    return route.fulfill({
      status,
      contentType: status >= 400 ? "application/problem+json" : "application/json",
      headers: {
        "access-control-allow-origin": origin,
        "access-control-allow-credentials": "true",
        "access-control-expose-headers": "ETag, Retry-After",
        ...headers,
      },
      body: JSON.stringify(body),
    });
  }

  protected problem(route: Route, status: number, code: string, detail?: string) {
    return this.reply(route, status, { title: code, status, code, ...(detail ? { detail } : {}) });
  }

  /** Answers one request. `install` hands it the requests of a page; `serveCors` the ones of a real server. */
  async handle(route: Route): Promise<void> {
    const request = route.request();
    const origin = request.headers().origin ?? "*";
    if (request.method() === "OPTIONS") {
      await route.fulfill({
        status: 204,
        headers: {
          "access-control-allow-origin": origin,
          "access-control-allow-credentials": "true",
          "access-control-allow-headers": "*",
          "access-control-allow-methods": "GET,POST,PATCH,OPTIONS",
        },
      });
      return;
    }
    const url = new URL(request.url());
    const path = url.pathname.replace(/^\/v1/, "");
    const body = request.postData() ? JSON.parse(request.postData() as string) : undefined;
    this.seen.push({ method: request.method(), path, body, headers: request.headers() });

    if (request.method() !== "GET" && this.failNext && !path.startsWith("/auth/")) {
      if (this.failAfter > 0) {
        this.failAfter -= 1;
      } else {
        const { status, code } = this.failNext;
        this.failNext = null;
        await this.problem(route, status, code);
        return;
      }
    }

    const parts = path.split("/").filter(Boolean);
    if (parts[0] === "auth") return this.authRoute(route, request.method(), parts[1] ?? "", body);
    if (!this.signedIn) return this.problem(route, 401, "unauthenticated");
    if (parts[0] === "outlets") return this.outletsRoute(route, request.method());
    if (parts[0] === "devices") return this.devicesRoute(route, request.method(), parts, url, body);
    const run = (): Promise<void> | undefined => {
      if (parts[0] === "categories") return this.categoriesRoute(route, request.method(), parts, url, body);
      if (parts[0] === "products")
        return this.productsRoute(route, request.method(), parts, url, body, request.headers()["if-match"]);
      return undefined;
    };
    if (parts[0] === "categories" || parts[0] === "products") {
      if (request.method() !== "POST") return run();
      return this.once(route, request.headers(), body, async () => void (await run()));
    }
    await this.problem(route, 404, "not_found");
  }

  private async outletsRoute(route: Route, method: string) {
    if (method !== "GET") return this.problem(route, 405, "method_not_allowed");
    return this.reply(route, 200, { items: this.outlets });
  }

  private async devicesRoute(
    route: Route,
    method: string,
    parts: string[],
    url: URL,
    body: { outlet_id?: string },
  ) {
    const headers = route.request().headers();
    if (!headers["x-business-id"]) return this.problem(route, 422, "business_required");
    if (method !== "GET" && headers["x-csrf-token"] !== "csrf-test") return this.problem(route, 403, "csrf");
    if (parts.length === 1 && method === "GET") {
      const outlet = url.searchParams.get("outlet_id");
      const items = this.devices.filter((d) => !outlet || d.outlet_id === outlet).map((d) => ({ ...d }));
      const wait = this.listDelayMs[outlet ?? ""] ?? 0;
      if (wait > 0) await new Promise((resolve) => setTimeout(resolve, wait));
      return this.reply(route, 200, { items, idle_after_days: this.idleAfterDays });
    }
    if (parts[1] === "pairing-codes" && method === "POST") {
      if (!this.outlets.some((o) => o.id === body?.outlet_id)) return this.problem(route, 404, "not_found");
      const code = this.pairingCode;
      this.pairingCode = String(Number(code) + 1).padStart(6, "0");
      return this.reply(route, 201, {
        code,
        expires_at: new Date(Date.now() + this.codeMinutes * 60_000).toISOString(),
      });
    }
    if (parts[2] === "revoke" && method === "POST") {
      const device = this.devices.find((d) => d.id === parts[1]);
      if (!device) return this.problem(route, 404, "not_found");
      if (device.status === "active") {
        device.status = "revoked";
        device.revoked_at = new Date().toISOString();
      }
      return route.fulfill({
        status: 204,
        headers: {
          "access-control-allow-origin": route.request().headers().origin ?? "*",
          "access-control-allow-credentials": "true",
        },
      });
    }
    return this.problem(route, 404, "not_found");
  }

  private async authRoute(
    route: Route,
    method: string,
    name: string,
    body: { login?: string; password?: string },
  ) {
    if (name === "login" && method === "POST") {
      if (this.wrongPasswords >= this.lockAfter)
        return this.reply(
          route,
          429,
          { title: "rate_limited", status: 429, code: "rate_limited" },
          { "retry-after": "600" },
        );
      if (body.login !== ACCOUNT.login || body.password !== ACCOUNT.password) {
        this.wrongPasswords += 1;
        return this.problem(route, 401, "invalid_credentials");
      }
      this.signedIn = true;
      return route.fulfill({
        status: 204,
        headers: {
          "access-control-allow-origin": route.request().headers().origin ?? "*",
          "access-control-allow-credentials": "true",
        },
      });
    }
    if (name === "session" && method === "GET") {
      if (!this.signedIn) return this.problem(route, 401, "unauthenticated");
      return this.reply(route, 200, {
        user: { id: "33333333-3333-4333-8333-333333333333", full_name: ACCOUNT.name },
        csrf_token: "csrf-test",
        businesses: this.businesses,
      });
    }
    if (name === "logout" && method === "POST") {
      this.signedIn = false;
      return route.fulfill({
        status: 204,
        headers: {
          "access-control-allow-origin": route.request().headers().origin ?? "*",
          "access-control-allow-credentials": "true",
        },
      });
    }
    return this.problem(route, 404, "not_found");
  }

  private async categoriesRoute(
    route: Route,
    method: string,
    parts: string[],
    url: URL,
    body: Record<string, unknown>,
  ) {
    if (method === "GET") {
      const all = url.searchParams.get("include_archived") === "true";
      return this.reply(route, 200, { items: this.categories.filter((c) => all || !c.archived) });
    }
    if (method === "POST") {
      const category = { id: body.id as string, name: body.name as string, sort: 0, archived: false };
      this.categories.push(category);
      return this.reply(route, 201, category);
    }
    const category = this.categories.find((c) => c.id === parts[1]);
    if (!category) return this.problem(route, 404, "not_found");
    Object.assign(category, body);
    return this.reply(route, 200, category);
  }

  private skuOwner(sku: string, except?: string): { product: Product; variant: Variant } | undefined {
    for (const product of this.products) {
      for (const variant of product.variants) {
        if (variant.sku === sku && variant.id !== except) return { product, variant };
      }
    }
    return undefined;
  }

  private async productsRoute(
    route: Route,
    method: string,
    parts: string[],
    url: URL,
    body: Record<string, unknown>,
    ifMatch?: string,
  ) {
    if (parts.length === 1) {
      if (method === "GET") {
        const q = (url.searchParams.get("q") ?? "").toLowerCase();
        const sku = url.searchParams.get("sku");
        const category = url.searchParams.get("category_id");
        const all = url.searchParams.get("include_archived") === "true";
        const items = this.products
          .filter((p) => all || !p.archived)
          .filter((p) => !category || p.category_id === category)
          .filter(
            (p) =>
              !q ||
              p.name.toLowerCase().includes(q) ||
              p.variants.some((v) => v.sku.toLowerCase().includes(q)),
          )
          .filter((p) => !sku || p.variants.some((v) => v.sku === sku))
          .sort((a, b) => a.name.localeCompare(b.name));
        return this.reply(route, 200, { items, next_cursor: null });
      }
      const sku = (body.sku as string | undefined) || `AUTO-${++this.counter}`;
      if (this.skuOwner(sku)) return this.problem(route, 409, "sku_taken");
      const product = this.addProduct(
        body.name as string,
        body.price as number,
        {
          id: body.id as string,
          category_id: (body.category_id as string | undefined) ?? null,
          kind: (body.kind as "item" | "service") ?? "item",
          track_stock: (body.track_stock as boolean) ?? true,
          tax_exempt: (body.tax_exempt as boolean) ?? false,
        },
        sku,
      );
      product.variants[0].cost = (body.cost as number | undefined) ?? null;
      product.variants[0].barcode = (body.barcode as string | undefined) ?? null;
      return this.reply(route, 201, product, { etag: this.etag(product.id) });
    }

    const product = this.products.find((p) => p.id === parts[1]);
    if (!product) return this.problem(route, 404, "not_found");
    if (method === "GET") {
      const snapshot = { ...product, variants: product.variants.map((v) => ({ ...v })) };
      if (this.readDelayMs > 0) await new Promise((resolve) => setTimeout(resolve, this.readDelayMs));
      return this.reply(route, 200, snapshot, { etag: this.etag(product.id) });
    }
    if (ifMatch && ifMatch !== this.etag(product.id)) return this.problem(route, 412, "version_conflict");

    if (parts[2] === "variants" && method === "POST") {
      const sku = (body.sku as string | undefined) || `AUTO-${++this.counter}`;
      if (this.skuOwner(sku)) return this.problem(route, 409, "sku_taken");
      product.variants.push({
        id: body.id as string,
        name: body.name as string,
        is_default: false,
        sku,
        barcode: (body.barcode as string) ?? null,
        price: body.price as number,
        cost: (body.cost as number) ?? null,
        archived: false,
      });
    } else if (parts[2] === "variants") {
      const variant = product.variants.find((v) => v.id === parts[3]);
      if (!variant) return this.problem(route, 404, "not_found");
      if (body.sku && this.skuOwner(body.sku as string, variant.id))
        return this.problem(route, 409, "sku_taken");
      if (body.archived === true && product.variants.filter((v) => !v.archived).length === 1)
        return this.problem(route, 422, "last_active_variant");
      Object.assign(variant, body);
    } else {
      Object.assign(product, body);
    }
    this.bump(product.id);
    return this.reply(route, parts[2] === "variants" && method === "POST" ? 201 : 200, product, {
      etag: this.etag(product.id),
    });
  }
}

/** Starts the tab with a business already chosen, as if the person had picked it earlier. */
export async function signIn(page: Page, businessId: string | null = BUSINESS): Promise<void> {
  await page.addInitScript(
    ([id]) => {
      if (id)
        sessionStorage.setItem("pos.web.session", JSON.stringify({ businessId: id, csrf: "csrf-test" }));
    },
    [businessId],
  );
}
