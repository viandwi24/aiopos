// The real `ApplyApi`: thin wrappers over the clients that exist in apps/web/src/lib (none of them is changed).
import { makeApiClient } from "../../../api/client.js";
import type { Result } from "../../../api/result.js";
import { session } from "../../../api/session.svelte.js";
import { CatalogApi } from "../../../catalog/api.js";
import { OnlineApi } from "../../../online/api.js";
import { PaymentMethodsApi } from "../../../payment-methods/api.js";
import { PlatformApi } from "../../../platform/api.js";
import { PriceTypesApi } from "../../../pricetypes/api.js";
import { SettingsApi } from "../../../settings/api.js";
import { StaffApi } from "../../../staff/api.js";
import { StorefrontApi } from "../../../storefront/api.js";
import { TablesApi } from "../../../tables/api.js";
import type { ApplyApi, ApplyResult } from "./types.js";

function lift<T, U>(r: Result<T>, map: (data: T) => U): ApplyResult<U> {
  return r.ok
    ? { ok: true, data: map(r.data) }
    : { ok: false, problem: { status: r.problem.status, code: r.problem.code } };
}
const same = <T>(r: Result<T>): ApplyResult<unknown> => lift(r, (d) => d);

export function realApi(): ApplyApi {
  const client = makeApiClient();
  const business = () => session.businessId;
  const settings = new SettingsApi(client, business);
  const methods = new PaymentMethodsApi(client, business);
  const platform = new PlatformApi(client, business);
  const tables = new TablesApi(client, business);
  const online = new OnlineApi(client, business);
  const priceTypes = new PriceTypesApi(client, business);
  const catalog = new CatalogApi(client, () => business() ?? "");
  const staff = new StaffApi(client, business);
  const storefront = new StorefrontApi(client, business);

  return {
    async setPreset(preset) {
      return same(await settings.setPreset(preset));
    },
    async patchSettings(patch) {
      // The patch holds only the columns the plan item named.
      return same(await settings.update(patch as Parameters<SettingsApi["update"]>[0]));
    },
    async setPaymentMethod(code, enabled) {
      return same(await methods.setEnabled(code, enabled));
    },
    async enableModule(key) {
      return same(await platform.setModule(key, true));
    },
    async outlets() {
      return lift(await settings.outlets(), (items) =>
        items.filter((o) => !("archived_at" in o && o.archived_at)),
      );
    },
    async tableNames(outletId) {
      return lift(await tables.floor(outletId), (floor) => floor.tables.map((t) => t.name));
    },
    async createTables(outletId, items) {
      return same(await tables.createTables(outletId, items));
    },
    async createDefaultChannels() {
      return same(await online.createDefaults());
    },
    async priceTypeNames() {
      return lift(await priceTypes.types(), (data) => (data.items ?? []).map((t) => t.name));
    },
    async createPriceType(body) {
      return same(await priceTypes.createType(body));
    },
    async categoryNames() {
      return lift(await catalog.listCategories(true), (data) => (data.items ?? []).map((c) => c.name));
    },
    async createCategory(id, name) {
      return same(await catalog.createCategory(id, name));
    },
    async createStaff(body) {
      return lift(await staff.create(body), (p) => ({ id: p.id }));
    },
    async storefrontSettings() {
      return lift(await storefront.overview(), (o) => ({ ...o.settings }) as Record<string, unknown>);
    },
    async saveStorefrontSettings(body) {
      return same(await storefront.saveSettings(body as Parameters<StorefrontApi["saveSettings"]>[0]));
    },
  };
}
