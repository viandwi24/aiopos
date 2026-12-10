import type { ApiClient } from "@pos/contracts";
import { guard, type Result } from "../api/result.js";

// The module and daily-sales calls of #42, on the typed client (`/modules`, `/modules/{module_key}/enable|disable`,
// `/insights/daily-tally`, contract of #136). `toModule` / `toTally` still check every answer by hand: the screens
// only see the types below, and a reply that is not what they need is a 502 `malformed_reply`, not a crash.

export type ModuleStatus = "trial" | "active" | "disabled";

export interface BusinessModule {
  key: string;
  /** The server's own name for the module; the app has its own wording for the keys it knows. */
  name: string;
  status: ModuleStatus;
  trial_ends_at: string | null;
  enabled_at: string | null;
  disabled_at: string | null;
}

export interface HourSales {
  /** 0 to 23, in the business time zone. */
  hour: number;
  order_count: number;
  /** Whole rupiah, gross. */
  revenue: number;
}

export interface DailyTally {
  /** The business-local day shown, `YYYY-MM-DD`. */
  date: string;
  /** IANA zone the hours are in. */
  timezone: string;
  /** True in v1: revenue is before void and refund, and the card must say so. */
  gross_only: boolean;
  /** When the module was last switched on; sales before that are not counted. */
  counting_since: string | null;
  order_count: number;
  revenue: number;
  hours: HourSales[];
}

/** Module key of the daily-sales card. */
export const DAILY_TALLY = "insights.daily_tally";

const malformed = { ok: false, problem: { status: 502, code: "malformed_reply" } } as const;

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null;
}

function optionalText(value: unknown): string | null {
  return typeof value === "string" && value !== "" ? value : null;
}

function count(value: unknown): number | null {
  return typeof value === "number" && Number.isSafeInteger(value) && value >= 0 ? value : null;
}

/** One module of an answer; an entry without a key or a known status is dropped (the screen cannot act on it). */
export function toModule(raw: unknown): BusinessModule | null {
  if (!isRecord(raw) || typeof raw.key !== "string" || raw.key === "") return null;
  if (raw.status !== "trial" && raw.status !== "active" && raw.status !== "disabled") return null;
  return {
    key: raw.key,
    name: optionalText(raw.name) ?? raw.key,
    status: raw.status,
    trial_ends_at: optionalText(raw.trial_ends_at),
    enabled_at: optionalText(raw.enabled_at),
    disabled_at: optionalText(raw.disabled_at),
  };
}

/** The daily sales of an answer, or null when it is not what the card needs. Hours are sorted and one per hour. */
export function toTally(raw: unknown): DailyTally | null {
  if (!isRecord(raw)) return null;
  const orders = count(raw.order_count);
  const revenue = count(raw.revenue);
  if (typeof raw.date !== "string" || typeof raw.timezone !== "string" || orders === null || revenue === null)
    return null;
  const byHour = new Map<number, HourSales>();
  for (const item of Array.isArray(raw.hours) ? raw.hours : []) {
    if (!isRecord(item)) return null;
    const hour = count(item.hour);
    const n = count(item.order_count);
    const rp = count(item.revenue);
    if (hour === null || hour > 23 || n === null || rp === null) return null;
    byHour.set(hour, { hour, order_count: n, revenue: rp });
  }
  return {
    date: raw.date,
    timezone: raw.timezone,
    // Anything but an explicit false is treated as gross: the safe wording is the one with the warning.
    gross_only: raw.gross_only !== false,
    counting_since: optionalText(raw.counting_since),
    order_count: orders,
    revenue,
    hours: [...byHour.values()].sort((a, b) => a.hour - b.hour),
  };
}

/** Module switches and the daily-sales read of the admin web. */
export class PlatformApi {
  constructor(
    private readonly client: ApiClient,
    private readonly business: () => string | null,
  ) {}

  #header() {
    return { "X-Business-Id": this.business() ?? "" };
  }

  async modules(): Promise<Result<{ items: BusinessModule[] }>> {
    const result = await guard(() => this.client.GET("/modules", { params: { header: this.#header() } }));
    if (!result.ok) return result;
    const items = isRecord(result.data) && Array.isArray(result.data.items) ? result.data.items : null;
    if (items === null) return malformed;
    return { ok: true, data: { items: items.flatMap((raw) => toModule(raw) ?? []) }, etag: result.etag };
  }

  /** Switching to a state the module is already in is fine: the server answers with the current state. */
  async setModule(key: string, on: boolean): Promise<Result<BusinessModule>> {
    const result = await guard(() =>
      this.client.POST(on ? "/modules/{module_key}/enable" : "/modules/{module_key}/disable", {
        params: { header: this.#header(), path: { module_key: key } },
        // The server keeps the answer under this key, so a retry after a dropped connection is not a second switch.
        headers: { "Idempotency-Key": crypto.randomUUID() },
      }),
    );
    if (!result.ok) return result;
    const module = toModule(result.data);
    return module ? { ok: true, data: module, etag: result.etag } : malformed;
  }

  /** `outletId` null reads all outlets of the business (the server's default); a day is today in the business zone. */
  async dailyTally(outletId: string | null): Promise<Result<DailyTally>> {
    const result = await guard(() =>
      this.client.GET("/insights/daily-tally", {
        params: { header: this.#header(), query: outletId ? { outlet_id: outletId } : {} },
      }),
    );
    if (!result.ok) return result;
    const tally = toTally(result.data);
    return tally ? { ok: true, data: tally, etag: result.etag } : malformed;
  }
}
