// Whole-number helpers of the recipe module (docs/specs/modules/fnb-recipes.md). Quantities are integers of g, ml
// or pcs; cost is whole rupiah per 1000 units (`cost_per_k`). Nothing here is a float: sums that may pass 2^53 use
// BigInt, the same rule as the server's `hpp`.
import { messages } from "#lib";
import type { Unit } from "./api.js";

const MAX = 1_000_000_000; // the server's MaxQty
const grouped = new Intl.NumberFormat("id-ID");

/** 1964 -> "1.964" (display only). */
export function formatCount(n: number): string {
  return grouped.format(n);
}

/** "964 gram", "-3 pcs". */
export function formatAmount(n: number, unit: Unit): string {
  return `${formatCount(n)} ${messages.recipes.units[unit]}`;
}

/** Digits only: "1500" -> 1500. Empty, a sign, a comma, a dot or letters -> null. Dot is not a thousand mark here. */
export function parseWhole(text: string): number | null {
  const t = text.trim();
  if (!/^\d{1,10}$/.test(t)) return null;
  const n = Number(t);
  return n <= MAX ? n : null;
}

/** Like parseWhole, with a leading "-" allowed, for adjustments. */
export function parseSigned(text: string): number | null {
  const t = text.trim();
  if (t.startsWith("-")) {
    const n = parseWhole(t.slice(1));
    return n === null || n === 0 ? null : -n;
  }
  return parseWhole(t);
}

/** What a person types as the price: per kg, per liter, per pcs. The server stores rupiah per 1000 units. */
export function toCostPerK(unit: Unit, price: number): number {
  return unit === "pcs" ? price * 1000 : price;
}

/** The price in the unit a person types, or null when it is not a whole rupiah in that unit (only via the API). */
export function fromCostPerK(unit: Unit, costPerK: number): number | null {
  if (unit !== "pcs") return costPerK;
  return costPerK % 1000 === 0 ? costPerK / 1000 : null;
}

/** HPP in whole rupiah of recipe lines: sum(qty x cost_per_k) first, then /1000 rounded half up, once. */
export function hppOf(lines: readonly { qty: number; cost_per_k: number }[]): number {
  let sum = 0n;
  for (const l of lines) sum += BigInt(l.qty) * BigInt(l.cost_per_k);
  return Number((sum + 500n) / 1000n);
}

/** Margin share in basis points, rounded down like the server; null when the price is 0. */
export function marginBp(price: number, hpp: number): number | null {
  if (price <= 0) return null;
  const n = BigInt(price - hpp) * 10000n;
  const d = BigInt(price);
  let q = n / d;
  if (n % d !== 0n && n < 0n) q -= 1n;
  return Number(q);
}

/** 7226 -> "72,26%". */
export function bpText(bp: number | null): string {
  if (bp === null) return "—";
  const neg = bp < 0;
  const abs = Math.abs(bp);
  return `${neg ? "-" : ""}${Math.floor(abs / 100)},${String(abs % 100).padStart(2, "0")}%`;
}
