import type { PlanItem } from "../../types-plan.js";
import { idFor } from "../ids.js";
import type { ApplyApi } from "../types.js";
import { fail, failed, key, ok, skipped } from "./shared.js";

type Input = Extract<PlanItem, { kind: "module_input" }>;

const MAX_TABLES = 200;

/** "Meja 1" to "Meja N"; names that exist already (any case) are not made again. */
async function tables(item: Input, api: ApplyApi) {
  const n = Number(item.values.count);
  if (!Number.isInteger(n) || n < 1 || n > MAX_TABLES) return failed(item.id, "invalid_count");
  const outlets = await api.outlets();
  if (!outlets.ok) return fail(item.id, outlets);
  const outlet = outlets.data[0];
  if (!outlet) return failed(item.id, "no_outlet");
  const have = await api.tableNames(outlet.id);
  if (!have.ok) return fail(item.id, have);
  const taken = new Set(have.data.map(key));
  const items: { id: string; name: string }[] = [];
  for (let i = 1; i <= n; i++) {
    const name = `Meja ${i}`;
    if (!taken.has(key(name))) items.push({ id: idFor(`${item.id}#${name}`), name });
  }
  if (items.length === 0) return skipped(item.id, "exists");
  // The server caps active tables per outlet (422 too_many_tables), shown as the item's code.
  const r = await api.createTables(outlet.id, items);
  return r.ok ? ok(item.id) : fail(item.id, r);
}

async function defaultChannels(item: Input, api: ApplyApi) {
  if (item.values.default_channels !== true) return skipped(item.id, "not_wanted");
  const r = await api.createDefaultChannels();
  return r.ok ? ok(item.id) : fail(item.id, r);
}

async function priceTypes(item: Input, api: ApplyApi) {
  const raw = item.values.names;
  const wanted = Array.isArray(raw) ? raw.map((s) => s.replace(/\s+/g, " ").trim()).filter(Boolean) : [];
  if (wanted.length === 0) return skipped(item.id, "nothing_to_do");
  const have = await api.priceTypeNames();
  if (!have.ok) return fail(item.id, have);
  const taken = new Set(have.data.map(key));
  let made = 0;
  for (const [i, name] of wanted.entries()) {
    if (taken.has(key(name))) continue;
    taken.add(key(name));
    const r = await api.createPriceType({ id: idFor(`${item.id}#${name}`), name, sort: i });
    if (!r.ok) return fail(item.id, r);
    made++;
  }
  return made > 0 ? ok(item.id) : skipped(item.id, "exists");
}

/**
 * The shop address: read the settings the server has now, put the slug in, save the whole object (the endpoint replaces
 * everything, so nothing else may change). A taken address comes back as `slug_taken`; the wizard lets the owner edit it.
 */
async function storefrontSlug(item: Input, api: ApplyApi) {
  const slug = item.values.slug;
  if (typeof slug !== "string" || slug === "") return skipped(item.id, "nothing_to_do");
  const current = await api.storefrontSettings();
  if (!current.ok) return fail(item.id, current);
  if (current.data.slug === slug) return skipped(item.id, "exists");
  const r = await api.saveStorefrontSettings({ ...current.data, slug });
  return r.ok ? ok(item.id) : fail(item.id, r);
}

export async function runModuleInput(item: Input, api: ApplyApi) {
  switch (item.op) {
    case "fnb.tables.bulk_create":
      return tables(item, api);
    case "online.default_channels":
      return defaultChannels(item, api);
    case "pricetypes.create_named":
      return priceTypes(item, api);
    case "storefront.set_slug":
      return storefrontSlug(item, api);
    default:
      return skipped(item.id, "not_supported");
  }
}
