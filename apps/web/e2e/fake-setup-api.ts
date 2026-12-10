// The quick-setup calls (CORE-37) on top of the platform fake: onboarding state, settings, preset, payment methods,
// modules with `depends_on`, tables, online channels and price types. Shapes follow the openapi of ONB-1.
import type { Route } from "@playwright/test";
import { FakePlatformApi } from "./fake-platform-api";

const DEPENDS: Record<string, string[]> = { "fnb.qr_order": ["fnb.tables"] };
const KEYS = [
  "fnb.tables",
  "fnb.qr_order",
  "sales.online_orders",
  "retail.price_types",
  "inventory.purchasing",
  "sales.storefront",
];

export class FakeSetupApi extends FakePlatformApi {
  override keys = KEYS;
  onboarding = {
    status: "not_started",
    step: null as string | null,
    subtype: null as string | null,
    answers: {} as Record<string, unknown>,
    version: 0,
    started_at: null as string | null,
    completed_at: null as string | null,
    updated_at: null as string | null,
  };
  settings: Record<string, unknown> = {
    tax_rate_bp: 0,
    service_charge_bp: 0,
    tax_name: "Pajak",
    tax_inclusive: false,
    order_types_enabled: false,
    service_order_types: [],
  };
  preset = "retail";
  methods = [
    { code: "cash", name: "Tunai", kind: "cash", enabled: true },
    { code: "qris", name: "QRIS", kind: "qris", enabled: false },
    { code: "transfer", name: "Transfer", kind: "manual", enabled: false },
  ];
  storefront: Record<string, unknown> = { slug: "", store_name: "Toko", outlet_id: "o1", pay_transfer: true };
  tables: string[] = [];
  priceTypes: string[] = [];
  channelsMade = 0;
  /** Calls that changed something, in order, as `METHOD /path`. */
  writes: string[] = [];
  /** Module keys in the order they were switched on. */
  enabledOrder: string[] = [];
  /** `once` per path: refuse the next write on this path with this problem. */
  refuseOnce = new Map<string, { status: number; code: string }>();

  override async handle(route: Route): Promise<void> {
    const request = route.request();
    const method = request.method();
    const path = new URL(request.url()).pathname.replace(/^\/v1/, "");
    const mine =
      method !== "OPTIONS" &&
      (path === "/modules" ||
        /^\/modules\/[^/]+\/enable$/.test(path) ||
        path.startsWith("/onboarding") ||
        path.startsWith("/settings") ||
        path.startsWith("/payment-methods") ||
        path.startsWith("/fnb/") ||
        path.startsWith("/online/") ||
        path.startsWith("/price-types") ||
        path.startsWith("/storefront"));
    if (!mine) return super.handle(route);
    if (method === "OPTIONS" || !this.signedIn) return super.handle(route);

    const raw = request.postData();
    const body = raw ? JSON.parse(raw) : undefined;
    const business = request.headers()["x-business-id"] ?? "";
    if (method !== "GET") this.writes.push(`${method} ${path}`);
    // A write, or a read of the progress (to show the 403 of a person without settings.manage), can be refused once.
    const refusal = method !== "GET" || path === "/onboarding" ? this.refuseOnce.get(path) : undefined;
    if (refusal) {
      this.refuseOnce.delete(path);
      return this.problem(route, refusal.status, refusal.code);
    }

    if (path === "/onboarding" && method === "GET") return this.reply(route, 200, this.onboarding);
    if (path === "/onboarding" && method === "PUT") {
      if (body.version !== this.onboarding.version)
        return this.reply(route, 409, { status: 409, code: "version_conflict", current: this.onboarding });
      this.onboarding = {
        ...this.onboarding,
        status: body.status ?? "in_progress",
        step: body.step ?? this.onboarding.step,
        subtype: body.subtype ?? this.onboarding.subtype,
        answers: body.answers,
        version: this.onboarding.version + 1,
        started_at: this.onboarding.started_at ?? new Date().toISOString(),
      };
      return this.reply(route, 200, this.onboarding);
    }
    if (path === "/onboarding/complete") {
      this.onboarding = { ...this.onboarding, status: "done", completed_at: new Date().toISOString() };
      return this.reply(route, 200, this.onboarding);
    }
    if (path === "/onboarding/events")
      return route.fulfill({ status: 204, headers: { "access-control-allow-origin": "*" } });

    if (path === "/modules" && method === "GET") {
      const own = this.modulesOf(business);
      const items = this.keys.map((key) => ({
        key,
        name: key,
        depends_on: DEPENDS[key] ?? [],
        status: own.get(key)?.status ?? "disabled",
        trial_ends_at: null,
        enabled_at: own.get(key)?.enabled_at ?? null,
        disabled_at: null,
      }));
      return this.reply(route, 200, { items });
    }
    const enable = path.match(/^\/modules\/([^/]+)\/enable$/);
    if (enable) {
      const key = decodeURIComponent(enable[1] as string);
      for (const dep of DEPENDS[key] ?? [])
        if (this.modulesOf(business).get(dep)?.status !== "active")
          return this.problem(route, 409, "module_dependency_missing");
      this.turnOn(key, business);
      if (!this.enabledOrder.includes(key)) this.enabledOrder.push(key);
      return this.reply(route, 200, { key, name: key, ...this.modulesOf(business).get(key) });
    }

    if (path === "/storefront" && method === "GET")
      return this.reply(route, 200, { settings: this.storefront, shop_url_path: null, link_url_path: null });
    if (path === "/storefront/settings" && method === "PUT") {
      this.storefront = { ...body };
      return this.reply(route, 200, this.storefront);
    }

    if (path === "/settings" && method === "GET")
      return this.reply(route, 200, { ...this.settings, preset: this.preset });
    if (path === "/settings" && method === "PATCH") {
      this.settings = { ...this.settings, ...body };
      return this.reply(route, 200, this.settings);
    }
    if (path === "/settings/preset") {
      this.preset = body.preset;
      return this.reply(route, 200, { preset: this.preset });
    }
    if (path === "/payment-methods" && method === "GET")
      return this.reply(route, 200, { items: this.methods });
    const method1 = path.match(/^\/payment-methods\/([^/]+)$/);
    if (method1 && method === "PATCH") {
      const found = this.methods.find((m) => m.code === method1[1]);
      if (!found) return this.problem(route, 404, "not_found");
      found.enabled = body.enabled;
      return this.reply(route, 200, found);
    }

    if (path === "/fnb/floor") {
      const outlet = new URL(request.url()).searchParams.get("outlet_id") ?? "";
      return this.reply(route, 200, {
        areas: [],
        tables: this.tables.map((name, i) => ({
          id: `t${i}`,
          outlet_id: outlet,
          area_id: null,
          area_name: null,
          name,
          seats: null,
          sort: i,
          status: "free",
          bills: [],
        })),
      });
    }
    if (path === "/fnb/tables" && method === "POST") {
      this.tables.push(...body.items.map((i: { name: string }) => i.name));
      return this.reply(route, 201, { items: body.items });
    }
    if (path === "/online/channels/defaults") {
      this.channelsMade += 1;
      return this.reply(route, 200, { items: [] });
    }
    if (path === "/price-types" && method === "GET")
      return this.reply(route, 200, {
        items: this.priceTypes.map((name, i) => ({ id: `p${i}`, name, sort: i, customer_count: 0 })),
      });
    if (path === "/price-types" && method === "POST") {
      this.priceTypes.push(body.name);
      return this.reply(route, 201, { id: body.id, name: body.name, sort: body.sort, customer_count: 0 });
    }
    return this.problem(route, 404, "not_found");
  }
}
