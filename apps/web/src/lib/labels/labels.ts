// Rules of the label page (PAR-15): paper templates, which variants become how many labels, and the barcode each one
// carries. Pure, so it is tested without a browser; the page only draws.
import { type BarcodeFormat, barcodeProblem, suggestFormat } from "@pos/ui/barcode";
import type { Product } from "../catalog/summary.js";

export type PaperId = "roll58" | "label33x15" | "a4_3x8";

export interface Paper {
  id: PaperId;
  /** CSS `@page size`. */
  pageSize: string;
  /** One label's box in millimetres. */
  labelWidthMm: number;
  labelHeightMm: number;
  columns: number;
  rows: number;
  /** Text size in points; the 33 x 15 mm sticker needs a small one. */
  fontPt: number;
}

/** Built-in templates. Rolls print one label per page; A4 prints a 3 x 8 grid (70 x 37.125 mm each). */
export const PAPERS: readonly Paper[] = [
  {
    id: "roll58",
    pageSize: "58mm 30mm",
    labelWidthMm: 58,
    labelHeightMm: 30,
    columns: 1,
    rows: 1,
    fontPt: 9,
  },
  {
    id: "label33x15",
    pageSize: "33mm 15mm",
    labelWidthMm: 33,
    labelHeightMm: 15,
    columns: 1,
    rows: 1,
    fontPt: 5,
  },
  { id: "a4_3x8", pageSize: "A4", labelWidthMm: 70, labelHeightMm: 37.125, columns: 3, rows: 8, fontPt: 9 },
];

export function paperOf(id: PaperId): Paper {
  return PAPERS.find((p) => p.id === id) ?? PAPERS[0];
}

export const perPage = (paper: Paper): number => paper.columns * paper.rows;

/** Most labels one print run makes; a bigger run is cut, so a typo (copies 9999) cannot hang the tab. */
export const MAX_LABELS = 500;

export type FormatChoice = BarcodeFormat | "auto";

export interface Fields {
  name: boolean;
  price: boolean;
  barcode: boolean;
}

/** One variant on the list, with the copies wanted. */
export interface LabelEntry {
  variantId: string;
  productId: string;
  productName: string;
  variantName: string;
  isDefault: boolean;
  price: number;
  sku: string;
  barcode: string | null;
  copies: number;
}

/** The variants a product offers for labels: not archived, one entry each. Copies start at 1. */
export function entriesOf(product: Product): LabelEntry[] {
  return product.variants
    .filter((v) => !v.archived)
    .map((v) => ({
      variantId: v.id,
      productId: product.id,
      productName: product.name,
      variantName: v.name,
      isDefault: v.is_default,
      price: v.price,
      sku: v.sku,
      barcode: v.barcode ?? null,
      copies: 1,
    }));
}

/** "Kopi" for a default variant, "Kopi Merah / S" otherwise. */
export function entryTitle(entry: Pick<LabelEntry, "productName" | "variantName" | "isDefault">): string {
  return entry.isDefault ? entry.productName : `${entry.productName} ${entry.variantName}`;
}

/** What the bars carry: the barcode, else the SKU (Code 128 reads any SKU). Empty when both are missing. */
export function codeValue(entry: Pick<LabelEntry, "barcode" | "sku">): string {
  return (entry.barcode ?? "").trim() || entry.sku.trim();
}

/** True when the variant has a barcode of its own; false means the button "Buatkan barcode internal" applies. */
export const hasOwnBarcode = (entry: Pick<LabelEntry, "barcode">): boolean =>
  (entry.barcode ?? "").trim() !== "";

/** Copies typed as text: a whole number from 1 to MAX_LABELS; anything else becomes 1. */
export function parseCopies(input: string): number {
  const n = Number(input.trim());
  if (!Number.isInteger(n) || n < 1) return 1;
  return Math.min(n, MAX_LABELS);
}

export interface Label {
  key: string;
  title: string;
  price: number;
  value: string;
  format: BarcodeFormat;
  /** Set when the value cannot be drawn in the chosen format; the page shows it instead of bars. */
  problem: ReturnType<typeof barcodeProblem>;
}

export function labelFor(entry: LabelEntry, choice: FormatChoice, copy: number): Label {
  const value = codeValue(entry);
  const format = choice === "auto" ? suggestFormat(value) : choice;
  return {
    key: `${entry.variantId}:${copy}`,
    title: entryTitle(entry),
    price: entry.price,
    value,
    format,
    problem: barcodeProblem(format, value),
  };
}

/** Every copy of every entry in order; `capped` is true when the run was cut at MAX_LABELS. */
export function expand(
  entries: readonly LabelEntry[],
  choice: FormatChoice,
): { labels: Label[]; capped: boolean } {
  const labels: Label[] = [];
  let capped = false;
  for (const entry of entries) {
    for (let copy = 0; copy < entry.copies; copy++) {
      if (labels.length >= MAX_LABELS) {
        capped = true;
        break;
      }
      labels.push(labelFor(entry, choice, copy));
    }
  }
  return { labels, capped };
}

/** Labels split into printed pages of `perPage` (the last page may be short). */
export function pages<T>(labels: readonly T[], paper: Paper): T[][] {
  const size = perPage(paper);
  const out: T[][] = [];
  for (let i = 0; i < labels.length; i += size) out.push(labels.slice(i, i + size));
  return out;
}

/** File name of a downloaded barcode picture: letters, digits and dashes only. */
export function pngName(
  entry: Pick<LabelEntry, "productName" | "variantName" | "isDefault">,
  value: string,
): string {
  const base = entryTitle(entry)
    .normalize("NFKD")
    .replace(/[^\w\s-]/g, "")
    .trim()
    .replace(/\s+/g, "-")
    .toLowerCase();
  const safe = value.replace(/[^\w-]/g, "");
  return `barcode-${base || "produk"}-${safe}.png`;
}
