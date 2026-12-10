// The stock levels list (CORE-28): one row per variant and outlet, searched and filtered in the browser once
// every page of the outlet is read. Low and negative come from the server (`low`, `negative`); this file only
// sorts, filters and counts them, and turns a typed minimum into the API's text.
import type { Role } from "../auth/api.js";
import type { StockLevel } from "./api.js";
import { fromApi, parseQty, toApi } from "./qty.js";

export type LevelState = "negative" | "low" | "ok";
export type LevelShow = "all" | "alerts" | "negative";

export const LEVEL_SHOWS: readonly LevelShow[] = ["all", "alerts", "negative"];

/** Negative wins over low: a minus balance is the louder problem (CORE-28 rule 3). */
export function levelState(level: Pick<StockLevel, "low" | "negative">): LevelState {
  if (level.negative) return "negative";
  if (level.low) return "low";
  return "ok";
}

/** "Kopi Susu · Besar", or the product name alone when the variant has no name of its own. */
export function itemName(row: { product_name: string; variant_name: string }): string {
  const variant = row.variant_name.trim();
  return variant === "" || variant === row.product_name
    ? row.product_name
    : `${row.product_name} · ${variant}`;
}

export interface LevelFilter {
  search: string;
  /** "" = every category, "none" = products without one, else a category id. */
  category: string;
  show: LevelShow;
}

export const NO_CATEGORY = "none";

export function emptyFilter(): LevelFilter {
  return { search: "", category: "", show: "all" };
}

export function isFiltered(filter: LevelFilter): boolean {
  return filter.search.trim() !== "" || filter.category !== "" || filter.show !== "all";
}

const RANK: Record<LevelState, number> = { negative: 0, low: 1, ok: 2 };

/** The rows a filter keeps, problems first, then by name and outlet. The category is the level's own `category_id`. */
export function filterLevels(levels: readonly StockLevel[], filter: LevelFilter): StockLevel[] {
  const words = filter.search.trim().toLowerCase().split(/\s+/).filter(Boolean);
  const kept = levels.filter((level) => {
    const state = levelState(level);
    if (filter.show === "alerts" && state === "ok") return false;
    if (filter.show === "negative" && state !== "negative") return false;
    if (filter.category) {
      const category = level.category_id ?? null;
      if (filter.category === NO_CATEGORY ? category !== null : category !== filter.category) return false;
    }
    if (words.length > 0) {
      const haystack = `${level.product_name} ${level.variant_name} ${level.sku}`.toLowerCase();
      if (!words.every((w) => haystack.includes(w))) return false;
    }
    return true;
  });
  return kept.sort(
    (a, b) =>
      RANK[levelState(a)] - RANK[levelState(b)] ||
      itemName(a).localeCompare(itemName(b), "id") ||
      a.outlet_name.localeCompare(b.outlet_name, "id"),
  );
}

export interface LevelStats {
  /** Distinct variants. */
  tracked: number;
  low: number;
  negative: number;
}

/** Rows at or under the minimum and under zero; each row (variant at one outlet) counts once. */
export function levelStats(levels: readonly StockLevel[]): LevelStats {
  let low = 0;
  let negative = 0;
  for (const level of levels) {
    const state = levelState(level);
    if (state === "negative") negative++;
    else if (state === "low") low++;
  }
  return { tracked: new Set(levels.map((l) => l.variant_id)).size, low, negative };
}

export type MinStockInput = { ok: true; value: string | null } | { ok: false };

/** A typed minimum: empty clears it (null), otherwise a quantity of 0 or more in the API's text. */
export function parseMinStock(input: string): MinStockInput {
  const parsed = parseQty(input);
  if (!parsed.ok) return parsed.reason === "empty" ? { ok: true, value: null } : { ok: false };
  return { ok: true, value: toApi(parsed.milli) };
}

/**
 * The server's verdict after a new minimum, so the row changes colour at once (the server's rule:
 * low = on hand at or under the minimum, negative = under zero). Re-read on the next load anyway.
 */
export function withMinStock(level: StockLevel, minStock: string | null): StockLevel {
  const have = fromApi(level.on_hand) ?? 0;
  const min = fromApi(minStock);
  return { ...level, min_stock: minStock, low: min !== null && have <= min, negative: have < 0 };
}

/**
 * Who may get write buttons before the server answers: the roles that hold `stock.adjust` by default
 * (docs/architecture/auth-and-roles.md). The screens still ask the server (`GET /stock/counts`, which needs
 * `stock.adjust`), since an owner can take the permission away; hiding a button is not a permission check.
 */
export function mayAdjust(role: Role | null): boolean {
  return role === "owner" || role === "manager" || role === "supervisor";
}
