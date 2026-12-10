// The module switches and the daily-sales read (#42) on top of the catalog fake. The shapes are Dimas's, from the openapi of
// PR #136 (`Module`, `DailyTally`); they are not in main's openapi until that merges, so this fake is where they are checked.
import type { Route } from "@playwright/test";
import { BUSINESS, FakeCatalogApi, type Seen } from "./fake-catalog-api";

export const TALLY = "insights.daily_tally";

export interface FakeModule {
  status: "trial" | "active" | "disabled";
  trial_ends_at: string | null;
  enabled_at: string | null;
  disabled_at: string | null;
}

export interface FakeSales {
  order_count: number;
  revenue: number;
  hours: { hour: number; order_count: number; revenue: number }[];
}

const NAMES: Record<string, string> = { [TALLY]: "Ringkasan harian" };

const OFF: FakeModule = { status: "disabled", trial_ends_at: null, enabled_at: null, disabled_at: null };

export class FakePlatformApi extends FakeCatalogApi {
  /** Module state by business, then key. A key never switched is disabled, like `List` on the server. */
  state = new Map<string, Map<string, FakeModule>>();
  /** The keys the server knows. */
  keys = [TALLY];
  /** Sales by outlet id; an outlet without an entry has none. */
  sales = new Map<string, FakeSales>();
  since = "2026-12-08T03:00:00Z";
  timezone = "Asia/Jakarta";
  date = "2026-12-09";
  /** Answer the module calls with this status (404 is a server that does not have the switches yet). */
  modulesDown: number | null = null;
  /** The query string of every daily-sales read, in order. */
  tallyQueries: string[] = [];
  /** Make the next daily-sales read fail once with this status. */
  tallyFailNext: number | null = null;
  /** Make the next switch fail once with this problem. */
  switchFailNext: { status: number; code: string } | null = null;
  /** Make the next module list read fail once with this status. */
  modulesFailNext: number | null = null;
  /** Hold the module list of a business until the promise resolves (a slow server). */
  modulesGate = new Map<string, Promise<void>>();
  /** Hold the next switch until the promise resolves. */
  switchGate: Promise<void> | null = null;
  /** Businesses whose module list answer has gone out, in order. */
  modulesAnswered: string[] = [];

  modulesOf(business: string): Map<string, FakeModule> {
    let own = this.state.get(business);
    if (!own) {
      own = new Map();
      this.state.set(business, own);
    }
    return own;
  }

  turnOn(key = TALLY, business = BUSINESS, extra: Partial<FakeModule> = {}) {
    this.modulesOf(business).set(key, {
      status: "active",
      trial_ends_at: null,
      enabled_at: this.since,
      disabled_at: null,
      ...extra,
    });
  }

  override async handle(route: Route): Promise<void> {
    const request = route.request();
    const url = new URL(request.url());
    const path = url.pathname.replace(/^\/v1/, "");
    const mine =
      request.method() !== "OPTIONS" && (path.startsWith("/modules") || path.startsWith("/insights/"));
    if (!mine) return super.handle(route);

    const body = request.postData() ? JSON.parse(request.postData() as string) : undefined;
    const seen: Seen = { method: request.method(), path, body, headers: request.headers() };
    this.seen.push(seen);
    if (!this.signedIn) return this.problem(route, 401, "unauthenticated");
    const business = seen.headers["x-business-id"];
    if (!business) return this.problem(route, 422, "business_required");
    if (this.modulesDown !== null && path.startsWith("/modules"))
      return this.problem(route, this.modulesDown, "not_found");

    const own = this.modulesOf(business);
    const view = (key: string) => ({ key, name: NAMES[key] ?? key, ...(own.get(key) ?? OFF) });

    if (path === "/modules" && request.method() === "GET") {
      await this.modulesGate.get(business);
      if (this.modulesFailNext !== null) {
        const status = this.modulesFailNext;
        this.modulesFailNext = null;
        return this.problem(route, status, "internal");
      }
      await this.reply(route, 200, { items: this.keys.map(view) });
      this.modulesAnswered.push(business);
      return;
    }

    const change = path.match(/^\/modules\/([^/]+)\/(enable|disable)$/);
    if (change && request.method() === "POST") {
      if (seen.headers["x-csrf-token"] !== "csrf-test") return this.problem(route, 403, "csrf");
      const key = decodeURIComponent(change[1] as string);
      if (!this.keys.includes(key)) return this.problem(route, 404, "module_unknown");
      if (this.switchFailNext) {
        const { status, code } = this.switchFailNext;
        this.switchFailNext = null;
        return this.problem(route, status, code);
      }
      const gate = this.switchGate;
      this.switchGate = null;
      return this.once(route, seen.headers, body, async () => {
        await gate;
        const now = new Date().toISOString();
        const was = own.get(key) ?? OFF;
        if (change[2] === "enable") {
          if (was.status === "disabled")
            own.set(key, { ...was, status: "active", enabled_at: was.enabled_at ?? now, disabled_at: null });
        } else if (was.status !== "disabled") {
          own.set(key, { ...was, status: "disabled", disabled_at: now });
        }
        await this.reply(route, 200, view(key));
      });
    }

    if (path === "/insights/daily-tally" && request.method() === "GET") {
      if (!own.get(TALLY) || own.get(TALLY)?.status === "disabled")
        return this.problem(route, 409, "module_not_active");
      if (this.tallyFailNext !== null) {
        const status = this.tallyFailNext;
        this.tallyFailNext = null;
        return this.problem(route, status, "internal");
      }
      this.tallyQueries.push(url.search);
      // No outlet_id means all outlets, like the server.
      const outlet = url.searchParams.get("outlet_id");
      const wanted = outlet ? [this.sales.get(outlet)] : [...this.sales.values()];
      const rows = wanted.flatMap((s) => (s ? [s] : []));
      // 24 rows, local hours 0 to 23, quiet hours as zero.
      const hours = Array.from({ length: 24 }, (_, hour) => {
        const mine = rows.flatMap((s) => s.hours.filter((h) => h.hour === hour));
        return {
          hour,
          order_count: mine.reduce((n, h) => n + h.order_count, 0),
          revenue: mine.reduce((n, h) => n + h.revenue, 0),
        };
      });
      return this.reply(route, 200, {
        date: this.date,
        timezone: this.timezone,
        gross_only: true,
        counting_since: own.get(TALLY)?.enabled_at ?? null,
        order_count: rows.reduce((n, s) => n + s.order_count, 0),
        revenue: rows.reduce((n, s) => n + s.revenue, 0),
        hours,
      });
    }
    return this.problem(route, 404, "not_found");
  }
}
