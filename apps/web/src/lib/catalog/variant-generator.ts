// "Buat dari dua atribut" (PAR-15): Warna Merah, Biru x Ukuran S, M, L gives "Merah / S" ... "Biru / L". Only the
// screen: each result is an ordinary variant (CORE-08), created through the same calls as one added by hand.
import { parseOptionalRupiah, parseRupiah } from "./price.js";

/** Most variants one generation may make (PAR-15). */
export const MAX_GENERATED = 100;

export interface GeneratorInput {
  /** Values of the first and second attribute, one per line or comma separated. */
  first: string;
  second: string;
  price: string;
  cost: string;
  /** Optional SKU stem: "TS" gives TS-1, TS-2, ... skipping any SKU already in use. */
  skuStem: string;
}

export interface GeneratedVariant {
  name: string;
  price: number;
  cost: number | null;
  sku: string;
}

export type GeneratorProblem =
  | "first_empty"
  | "second_empty"
  | "too_many"
  | "price_invalid"
  | "cost_invalid"
  | "duplicate_value";

/** Values typed as a list: split on newline, comma or semicolon, trimmed, empty dropped, repeats (any case) kept once. */
export function splitValues(text: string): string[] {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const raw of text.split(/[\n,;]/)) {
    const value = raw.trim().replace(/\s+/g, " ");
    if (value === "" || seen.has(value.toLowerCase())) continue;
    seen.add(value.toLowerCase());
    out.push(value);
  }
  return out;
}

/** Combinations in reading order: every second value under the first one ("Merah / S", "Merah / M", ...). */
export function combine(first: readonly string[], second: readonly string[]): string[] {
  return first.flatMap((a) => second.map((b) => `${a} / ${b}`));
}

/**
 * The variants to create, or the problem. `takenNames` and `takenSkus` are what the product (or the business, for
 * SKUs the screen knows of) already has: a name that exists is refused, a stem SKU that exists is skipped over.
 */
export function generate(
  input: GeneratorInput,
  takenNames: readonly string[] = [],
  takenSkus: readonly string[] = [],
): { ok: true; variants: GeneratedVariant[] } | { ok: false; problem: GeneratorProblem } {
  const first = splitValues(input.first);
  const second = splitValues(input.second);
  if (first.length === 0) return { ok: false, problem: "first_empty" };
  if (second.length === 0) return { ok: false, problem: "second_empty" };
  if (first.length * second.length > MAX_GENERATED) return { ok: false, problem: "too_many" };
  const price = parseRupiah(input.price);
  if (price === null) return { ok: false, problem: "price_invalid" };
  const cost = parseOptionalRupiah(input.cost);
  if (cost === null) return { ok: false, problem: "cost_invalid" };
  const names = combine(first, second);
  const existing = new Set(takenNames.map((n) => n.trim().toLowerCase()));
  if (names.some((n) => existing.has(n.toLowerCase()))) return { ok: false, problem: "duplicate_value" };

  const used = new Set(takenSkus.map((s) => s.toLowerCase()));
  const stem = input.skuStem.trim();
  let counter = 0;
  const variants = names.map((name) => {
    let sku = "";
    if (stem !== "") {
      do {
        counter++;
        sku = `${stem}-${counter}`;
      } while (used.has(sku.toLowerCase()));
      used.add(sku.toLowerCase());
    }
    return { name, price, cost: cost ?? null, sku };
  });
  return { ok: true, variants };
}
