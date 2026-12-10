// The calls the executor needs, as narrow functions (injectable in tests; `realApi()` in api.ts wraps the clients that exist).
import type { InlineValue, Preset, ServiceOrderType } from "../types-plan.js";

export type ApplyResult<T> = { ok: true; data: T } | { ok: false; problem: { status: number; code: string } };

export interface SettingsPatchBody {
  tax_rate_bp?: number;
  service_charge_bp?: number;
  tax_name?: string;
  tax_inclusive?: boolean;
  order_types_enabled?: boolean;
  service_order_types?: ServiceOrderType[];
}

export interface NewStaff {
  id: string;
  display_name: string;
  role: "cashier";
  pin: string;
  all_outlets: true;
}

export interface ApplyApi {
  setPreset(preset: Preset): Promise<ApplyResult<unknown>>;
  patchSettings(patch: SettingsPatchBody): Promise<ApplyResult<unknown>>;
  setPaymentMethod(code: string, enabled: boolean): Promise<ApplyResult<unknown>>;
  enableModule(key: string): Promise<ApplyResult<unknown>>;
  /** Ids of the outlets, first one is the default. */
  outlets(): Promise<ApplyResult<{ id: string }[]>>;
  /** Names of the active tables of an outlet. */
  tableNames(outletId: string): Promise<ApplyResult<string[]>>;
  createTables(outletId: string, items: { id: string; name: string }[]): Promise<ApplyResult<unknown>>;
  createDefaultChannels(): Promise<ApplyResult<unknown>>;
  priceTypeNames(): Promise<ApplyResult<string[]>>;
  createPriceType(body: { id: string; name: string; sort: number }): Promise<ApplyResult<unknown>>;
  /** Names of the categories, archived ones included. */
  categoryNames(): Promise<ApplyResult<string[]>>;
  createCategory(id: string, name: string): Promise<ApplyResult<unknown>>;
  createStaff(body: NewStaff): Promise<ApplyResult<{ id: string }>>;
  /** The whole storefront settings object as the server has it now (PUT replaces all of it). */
  storefrontSettings(): Promise<ApplyResult<Record<string, unknown>>>;
  saveStorefrontSettings(body: Record<string, unknown>): Promise<ApplyResult<unknown>>;
}

export type Values = Record<string, InlineValue>;
