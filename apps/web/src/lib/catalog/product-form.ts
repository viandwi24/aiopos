// Form rules of the product sheet, kept out of the component so they are tested without a browser.
import type { CreateProduct, CreateVariant, UpdateProduct, UpdateVariant } from "./api.js";
import { parseOptionalRupiah, parseRupiah } from "./price.js";
import type { Product, Variant } from "./summary.js";

/** One variant as the form holds it: text as typed. `id` is null until the server has it. */
export interface Row {
  key: string;
  id: string | null;
  name: string;
  price: string;
  cost: string;
  sku: string;
  barcode: string;
  archived: boolean;
}

export interface Fields {
  name: string;
  categoryId: string;
  kind: "item" | "service";
  trackStock: boolean;
  taxExempt: boolean;
  /** The product is subject to the extra fees that apply to flagged products only (PAR-16). */
  feeFlag: boolean;
  /** The photo (PAR-01), a file id; "" for none. */
  imageFileId: string;
}

export interface FormErrors {
  name?: string;
  prices: Record<string, string>;
  costs: Record<string, string>;
}

export function newRow(key: string, name = ""): Row {
  return { key, id: null, name, price: "", cost: "", sku: "", barcode: "", archived: false };
}

export function rowOf(variant: Variant): Row {
  return {
    key: variant.id,
    id: variant.id,
    name: variant.name,
    price: String(variant.price),
    cost: variant.cost == null ? "" : String(variant.cost),
    sku: variant.sku,
    barcode: variant.barcode ?? "",
    archived: variant.archived,
  };
}

export function fieldsOf(product: Product): Fields {
  return {
    name: product.name,
    categoryId: product.category_id ?? "",
    kind: product.kind,
    trackStock: product.track_stock,
    taxExempt: product.tax_exempt,
    feeFlag: product.fee_flag === true,
    imageFileId: product.image_file_id ?? "",
  };
}

export const emptyFields: Fields = {
  name: "",
  categoryId: "",
  kind: "item",
  trackStock: true,
  taxExempt: false,
  feeFlag: false,
  imageFileId: "",
};

/** Messages are passed in so this file has no wording. */
export interface Words {
  nameRequired: string;
  priceInvalid: string;
  costInvalid: string;
}

/** Name and price are the only required things (CORE-08 rule 1). Archived rows are not checked. */
export function validate(fields: Fields, rows: Row[], words: Words): FormErrors {
  const errors: FormErrors = { prices: {}, costs: {} };
  if (fields.name.trim() === "") errors.name = words.nameRequired;
  for (const row of rows) {
    if (row.archived) continue;
    if (parseRupiah(row.price) === null) errors.prices[row.key] = words.priceInvalid;
    if (parseOptionalRupiah(row.cost) === null) errors.costs[row.key] = words.costInvalid;
  }
  return errors;
}

export function hasErrors(errors: FormErrors): boolean {
  return (
    errors.name !== undefined || Object.keys(errors.prices).length > 0 || Object.keys(errors.costs).length > 0
  );
}

/** Body for a new product. Empty optional boxes are left out, so the server fills SKU by itself. */
export function createBody(id: string, fields: Fields, row: Row): CreateProduct {
  const price = parseRupiah(row.price) ?? 0;
  const cost = parseOptionalRupiah(row.cost);
  return {
    id,
    name: fields.name.trim(),
    price,
    kind: fields.kind,
    track_stock: fields.kind === "item" ? fields.trackStock : false,
    tax_exempt: fields.taxExempt,
    ...(fields.feeFlag ? { fee_flag: true } : {}),
    ...(fields.categoryId ? { category_id: fields.categoryId } : {}),
    ...(typeof cost === "number" ? { cost } : {}),
    ...(row.sku.trim() ? { sku: row.sku.trim() } : {}),
    ...(row.barcode.trim() ? { barcode: row.barcode.trim() } : {}),
  };
}

/** Only what changed; `category_id: null` takes the category off. Empty object when nothing changed. */
export function productPatch(before: Fields, after: Fields): UpdateProduct {
  const patch: UpdateProduct = {};
  if (after.name.trim() !== before.name) patch.name = after.name.trim();
  if (after.categoryId !== before.categoryId)
    patch.category_id = after.categoryId === "" ? null : after.categoryId;
  if (after.kind !== before.kind) patch.kind = after.kind;
  if (after.trackStock !== before.trackStock) patch.track_stock = after.trackStock;
  if (after.taxExempt !== before.taxExempt) patch.tax_exempt = after.taxExempt;
  if (after.feeFlag !== before.feeFlag) patch.fee_flag = after.feeFlag;
  if (after.imageFileId !== before.imageFileId)
    patch.image_file_id = after.imageFileId === "" ? null : after.imageFileId;
  return patch;
}

/** Only what changed on an existing variant; an emptied cost or barcode becomes `null`. */
export function variantPatch(before: Variant, after: Row): UpdateVariant {
  const patch: UpdateVariant = {};
  if (after.name.trim() !== before.name) patch.name = after.name.trim();
  const price = parseRupiah(after.price);
  if (price !== null && price !== before.price) patch.price = price;
  const cost = parseOptionalRupiah(after.cost);
  if (cost !== null && (cost ?? null) !== (before.cost ?? null)) patch.cost = cost ?? null;
  if (after.sku.trim() !== before.sku && after.sku.trim() !== "") patch.sku = after.sku.trim();
  if ((after.barcode.trim() || null) !== (before.barcode ?? null))
    patch.barcode = after.barcode.trim() || null;
  if (after.archived !== before.archived) patch.archived = after.archived;
  return patch;
}

export function newVariantBody(id: string, row: Row): CreateVariant {
  const cost = parseOptionalRupiah(row.cost);
  return {
    id,
    name: row.name.trim() || "Varian",
    price: parseRupiah(row.price) ?? 0,
    ...(typeof cost === "number" ? { cost } : {}),
    ...(row.sku.trim() ? { sku: row.sku.trim() } : {}),
    ...(row.barcode.trim() ? { barcode: row.barcode.trim() } : {}),
  };
}
