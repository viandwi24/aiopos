// Puts what the server sends (bootstrap pages and pulls) into the local tables. Entities: `category`, `product`
// (with its variants and `modifier_group_ids` inside), `modifier_group` (with its active options, CORE-09),
// `payment_method` (CORE-18), `discount_preset` (PAR-02), `staff` (docs/architecture/offline-sync.md section 2) and `settings` (one record
// per business, kept as the `settings` meta value the cashier reads) and `open_order` (the outlet's open bills,
// CORE-14), `customer` and `receivable` (CORE-30, CORE-20). Anything else is ignored.
//
// Rules: one batch is one atomic write, and applying the same change twice leaves the same rows (the engine
// may repeat a page after a crash). The store cannot delete, so `archive` marks the row (`archived_at`); for
// staff the hash is blanked as well, so that person's PIN is refused. One malformed row is skipped and
// counted, it never blocks the rest of the page.

import type { Change, LocalStore, Row } from "@pos/sync";
import { CUSTOMERS_TABLE, RECEIVABLES_TABLE } from "../cashier/customers";
import { DISCOUNT_PRESETS_TABLE } from "../cashier/discounts";
import { PAYMENT_METHODS_TABLE } from "../cashier/methods";
import { OPEN_ORDERS_TABLE, readOpenBill } from "../cashier/openbill";
import { readChargesChecked } from "../cashier/pricing";
import { META } from "../cashier/repository";
import { STAFF_TABLE, type StaffRow } from "../cashier/staff";
import type { CashierSettings, OrderType, PricingFee, PricingTax } from "../cashier/types";
import { applyModuleChange } from "../modules/apply";
import { readTable, TABLE_ENTITY, TABLES_TABLE } from "../modules/tables/rows";

export interface ApplyResult {
  /** Rows written. */
  written: number;
  /** Changes for entities this app does not know, or rows that were not valid. */
  skipped: number;
}

type Data = Record<string, unknown>;

const isData = (v: unknown): v is Data => typeof v === "object" && v !== null && !Array.isArray(v);
const text = (v: unknown): string | null => (typeof v === "string" && v !== "" ? v : null);
const int = (v: unknown): number | null => (typeof v === "number" && Number.isSafeInteger(v) ? v : null);

type Put = { table: string; row: Row };

function categoryRow(id: string, d: Data): Row | null {
  const name = text(d.name);
  if (!name) return null;
  return { id, name, sort: int(d.sort) ?? 0, archived_at: null };
}

const ORDER_TYPES: readonly OrderType[] = ["dine_in", "takeaway", "delivery"];
const ROUNDING = ["none", "up", "down", "nearest"] as const;

/**
 * Several taxes and extra fees (PAR-16) from the "settings" entity: `taxes` is the default tax (when above 0) then the
 * extra ones, only when there are extra ones; `fees` only when there are some. Nothing for a one-tax business.
 */
function settingsCharges(d: Data, defaultRate: number): { taxes?: PricingTax[]; fees?: PricingFee[] } | null {
  const { charges: read, dropped } = readChargesChecked({ taxes: d.extra_taxes, fees: d.fees });
  if (dropped > 0) return null; // the server validates these; a broken list must not fall back to one tax
  const extra = read.taxes ?? [];
  const name = text(d.tax_name) ?? "Pajak";
  return {
    ...(extra.length > 0
      ? { taxes: [...(defaultRate > 0 ? [{ name, rate_bp: defaultRate }] : []), ...extra] }
      : {}),
    ...(read.fees ? { fees: read.fees } : {}),
  };
}

/** The tablet's view of the "settings" entity. A value that is missing or wrong makes the whole record invalid. */
function settingsValue(d: Data): CashierSettings | null {
  const tax = int(d.tax_rate_bp);
  const service = int(d.service_charge_bp);
  const unit = int(d.rounding_unit);
  const mode = ROUNDING.find((r) => r === d.rounding_mode);
  if (tax === null || tax < 0 || tax > 10000 || service === null || service < 0 || service > 10000)
    return null;
  if (!mode || unit === null || unit < 1) return null;
  const types = Array.isArray(d.service_order_types)
    ? d.service_order_types.filter((t): t is OrderType => ORDER_TYPES.includes(t as OrderType))
    : [];
  const charges = settingsCharges(d, tax);
  if (!charges) return null;
  const r = isData(d.receipt) ? d.receipt : {};
  return {
    timezone: text(d.timezone) ?? "Asia/Jakarta",
    order_types_enabled: d.order_types_enabled !== false,
    default_order_type: "dine_in",
    shift_required: d.shift_required !== false,
    tax_rate_bp: tax,
    tax_inclusive: d.tax_inclusive === true,
    tax_includes_service: d.tax_includes_service === true,
    service_charge_bp: service,
    service_order_types: types,
    rounding_mode: mode,
    rounding_unit: unit,
    ...charges,
    receipt: {
      ...(text(r.business_name) ? { business_name: text(r.business_name) as string } : {}),
      ...(text(r.outlet_name) ? { outlet_name: text(r.outlet_name) as string } : {}),
      ...(text(r.address) ? { address: text(r.address) as string } : {}),
      ...(typeof r.footer === "string" && r.footer !== "" ? { footer: r.footer } : {}),
      ...(typeof r.auto_print === "boolean" ? { auto_print: r.auto_print } : {}),
      // CORE-21 rule 3: the receipt_show_* settings of the business.
      ...(typeof r.show_logo === "boolean" ? { show_logo: r.show_logo } : {}),
      ...(text(r.logo_file_id) ? { logo_file_id: text(r.logo_file_id) as string } : {}),
      ...(typeof r.show_address === "boolean" ? { show_address: r.show_address } : {}),
      ...(typeof r.show_cashier === "boolean" ? { show_cashier: r.show_cashier } : {}),
      ...(typeof r.show_qr === "boolean" ? { show_qr: r.show_qr } : {}),
    },
  };
}

export async function applyChanges(
  store: LocalStore,
  changes: ReadonlyArray<Change>,
  now: () => Date = () => new Date(),
): Promise<ApplyResult> {
  const stamp = now().toISOString();
  let skipped = 0;
  let variants: Row[] | null = null;
  let settings: CashierSettings | null = null;
  const variantsOf = async (productId: string): Promise<Row[]> => {
    variants ??= await store.list("product_variants");
    return variants.filter((v) => v.product_id === productId);
  };
  // Later changes in the same batch win: keep one put per row.
  const last = new Map<string, Put>();
  const put = (table: string, row: Row) => last.set(`${table}/${row.id}`, { table, row });

  for (const c of changes) {
    const id = text(c.entity_id);
    if (!id || (c.op !== "upsert" && c.op !== "archive")) {
      skipped++;
      continue;
    }
    const data = isData(c.data) ? c.data : null;
    switch (c.entity) {
      case "category": {
        if (c.op === "archive" || data?.archived === true) {
          put("categories", {
            ...((await store.get("categories", id)) ?? { id, name: "", sort: 0 }),
            archived_at: stamp,
          });
          break;
        }
        const row = data && categoryRow(id, data);
        if (row) put("categories", row);
        else skipped++;
        break;
      }
      case "product": {
        if (c.op === "archive" || data?.archived === true) {
          put("products", { ...((await store.get("products", id)) ?? { id, name: "" }), archived_at: stamp });
          break;
        }
        const name = data && text(data.name);
        if (!data || !name || !Array.isArray(data.variants)) {
          skipped++;
          break;
        }
        put("products", {
          id,
          name,
          category_id: text(data.category_id),
          kind: text(data.kind) ?? "item",
          track_stock: data.track_stock === true,
          tax_exempt: data.tax_exempt === true,
          fee_flag: data.fee_flag === true,
          image_file_id: text(data.image_file_id),
          modifier_group_ids: Array.isArray(data.modifier_group_ids)
            ? data.modifier_group_ids.filter((g): g is string => typeof g === "string" && g !== "")
            : [],
          archived_at: null,
        });
        // The same product twice in one batch: the later state replaces the earlier variants too.
        for (const [key, p] of last)
          if (p.table === "product_variants" && p.row.product_id === id) last.delete(key);
        const seen = new Set<string>();
        data.variants.forEach((raw, index) => {
          const vid = isData(raw) ? text(raw.id) : null;
          const price = isData(raw) ? int(raw.price) : null;
          if (!isData(raw) || !vid || price === null || price < 0) {
            skipped++;
            return;
          }
          seen.add(vid);
          put("product_variants", {
            id: vid,
            product_id: id,
            name: typeof raw.name === "string" ? raw.name : "",
            is_default: raw.is_default === true,
            sku: typeof raw.sku === "string" ? raw.sku : "",
            barcode: text(raw.barcode),
            price,
            sort: index,
            archived_at: raw.archived === true ? stamp : null,
          });
        });
        // A variant the server no longer lists for this product is gone from the shelf.
        for (const old of await variantsOf(id)) {
          if (!seen.has(old.id) && !old.archived_at) put("product_variants", { ...old, archived_at: stamp });
        }
        break;
      }
      case "modifier_group": {
        if (c.op === "archive" || data?.archived === true) {
          put("modifier_groups", {
            ...((await store.get("modifier_groups", id)) ?? { id, name: "", options: [] }),
            archived_at: stamp,
          });
          break;
        }
        const row = data && groupRow(id, data);
        if (row) put("modifier_groups", row);
        else skipped++;
        break;
      }
      case "payment_method": {
        // A method the owner switched off arrives as archive; the pay screen stops offering it (CORE-18).
        if (c.op === "archive") {
          const old = await store.get(PAYMENT_METHODS_TABLE, id);
          put(PAYMENT_METHODS_TABLE, {
            ...(old ?? { id, code: "", name: "", kind: "manual", sort: 0 }),
            archived_at: stamp,
          });
          break;
        }
        const row = data && methodRow(id, data);
        if (row) put(PAYMENT_METHODS_TABLE, row);
        else skipped++;
        break;
      }
      case "discount_preset": {
        // A preset the owner switched off or archived arrives as archive; the dialog stops offering it (PAR-02).
        if (c.op === "archive") {
          const old = await store.get(DISCOUNT_PRESETS_TABLE, id);
          put(DISCOUNT_PRESETS_TABLE, {
            ...(old ?? { id, name: "", kind: "percent", value: 0, scope: "both", sort: 0 }),
            archived_at: stamp,
          });
          break;
        }
        const row = data && presetRow(id, data);
        if (row) put(DISCOUNT_PRESETS_TABLE, row);
        else skipped++;
        break;
      }
      case "staff": {
        if (c.op === "archive") {
          const old = await store.get<StaffRow>(STAFF_TABLE, id);
          put(STAFF_TABLE, removedStaff(id, old, stamp));
          break;
        }
        const row = data && staffRow(id, data);
        if (row) put(STAFF_TABLE, row);
        else skipped++;
        break;
      }
      case "open_order": {
        // CORE-14: the outlet's open bills. A paid, split or voided bill arrives as archive and leaves the list.
        if (c.op === "archive") {
          const old = await store.get(OPEN_ORDERS_TABLE, id);
          put(OPEN_ORDERS_TABLE, { ...(old ?? { id }), id, archived_at: stamp });
          break;
        }
        if (data && readOpenBill({ ...data, id }))
          put(OPEN_ORDERS_TABLE, { ...data, id, local: false, archived_at: null });
        else skipped++;
        break;
      }
      case "customer":
      case "receivable": {
        // CORE-30, CORE-20: customers of the business and its open kasbon. Paid or written off arrives as archive.
        const table = c.entity === "customer" ? CUSTOMERS_TABLE : RECEIVABLES_TABLE;
        if (c.op === "archive") {
          put(table, { ...((await store.get(table, id)) ?? { id }), id, archived_at: stamp });
          break;
        }
        const row = data && (c.entity === "customer" ? customerRow(id, data) : receivableRow(id, data));
        if (row) put(table, row);
        else skipped++;
        break;
      }
      case TABLE_ENTITY: {
        // Module fnb.tables: the outlet's tables with the open bills on them. An archived table leaves the floor.
        if (c.op === "archive") {
          put(TABLES_TABLE, {
            ...((await store.get(TABLES_TABLE, id)) ?? { id, name: "" }),
            id,
            archived_at: stamp,
          });
          break;
        }
        const row = data && readTable(id, data);
        if (row) put(TABLES_TABLE, row);
        else skipped++;
        break;
      }
      case "settings": {
        // The server never archives settings; the last valid upsert of the batch is the current state.
        const value = c.op === "upsert" && data ? settingsValue(data) : null;
        if (value) settings = value;
        else skipped++;
        break;
      }
      default: {
        // Entities of modules, and the module switch itself (modules/apply.ts); anything else is not for this app.
        const done = await applyModuleChange(store, c, id, data, stamp, put);
        if (done !== "ok") skipped++;
      }
    }
  }

  const list = [...last.values()];
  if (list.length > 0) await store.write({ puts: list });
  if (settings) await store.setMeta(META.settings, settings);
  return { written: list.length + (settings ? 1 : 0), skipped };
}

/** `{id, name, min_select, max_select, sort, options: [{id, name, price_delta, sort}]}` (docs/specs/catalog.md CORE-09). */
function groupRow(id: string, d: Data): Row | null {
  const name = text(d.name);
  const min = int(d.min_select);
  const max = int(d.max_select);
  if (!name || min === null || max === null || min < 0 || max < 1 || min > max || !Array.isArray(d.options))
    return null;
  const options = d.options.flatMap((o, i) => {
    if (!isData(o)) return [];
    const oid = text(o.id);
    const oname = text(o.name);
    const delta = int(o.price_delta);
    if (!oid || !oname || delta === null || delta < 0) return [];
    return [{ id: oid, name: oname, price_delta: delta, sort: int(o.sort) ?? i }];
  });
  return { id, name, min_select: min, max_select: max, sort: int(d.sort) ?? 0, options, archived_at: null };
}

/** DeviceCustomer: `{id, name, phone, note, receivable_limit, updated_at}`. */
function customerRow(id: string, d: Data): Row | null {
  const name = text(d.name);
  if (!name) return null;
  const limit = int(d.receivable_limit);
  return {
    id,
    name,
    phone: text(d.phone),
    note: text(d.note),
    address: text(d.address),
    member_hash: text(d.member_hash),
    receivable_limit: limit !== null && limit >= 0 ? limit : null,
    updated_at: text(d.updated_at),
    local: false,
    archived_at: null,
  };
}

/** DeviceReceivable: an open kasbon. */
function receivableRow(id: string, d: Data): Row | null {
  const customer = text(d.customer_id);
  const amount = int(d.amount);
  const paid = int(d.paid_amount);
  const outstanding = int(d.outstanding);
  const due = text(d.due_date);
  if (!customer || amount === null || amount < 0 || paid === null || outstanding === null || !due)
    return null;
  return {
    id,
    customer_id: customer,
    order_id: text(d.order_id),
    order_number: text(d.order_number) ?? "",
    outlet_id: text(d.outlet_id),
    amount,
    paid_amount: paid,
    outstanding,
    due_date: due,
    created_at: text(d.created_at),
    archived_at: null,
  };
}

const METHOD_KINDS = ["cash", "qris", "manual", "receivable"];

/** `{id, code, name, kind, sort}` (DevicePaymentMethod). */
function methodRow(id: string, d: Data): Row | null {
  const code = text(d.code);
  const name = text(d.name);
  const kind = text(d.kind);
  if (!code || !name || !kind || !METHOD_KINDS.includes(kind)) return null;
  return { id, code, name, kind, sort: int(d.sort) ?? 0, archived_at: null };
}

/** `{id, name, kind, value, scope, sort}` (DeviceDiscountPreset): kind and value as of a typed discount. */
function presetRow(id: string, d: Data): Row | null {
  const name = text(d.name);
  const kind = text(d.kind);
  const scope = text(d.scope);
  const value = int(d.value);
  if (!name || (kind !== "percent" && kind !== "amount")) return null;
  if (scope !== "order" && scope !== "line" && scope !== "both") return null;
  if (value === null || value < 1 || (kind === "percent" && value > 10_000)) return null;
  return { id, name, kind, value, scope, sort: int(d.sort) ?? 0, archived_at: null };
}

function staffRow(id: string, d: Data): StaffRow | null {
  const name = text(d.display_name);
  const hash = text(d.pin_hash);
  const len = int(d.pin_length);
  if (!name || !hash || len === null || len < 4 || len > 6) return null;
  return {
    id,
    display_name: name,
    role: text(d.role) ?? "cashier",
    pin_hash: hash,
    pin_length: len,
    pin_updated_at: text(d.pin_updated_at),
    permissions: Array.isArray(d.permissions)
      ? d.permissions.filter((p): p is string => typeof p === "string")
      : [],
    discount_limit_bp: int(d.discount_limit_bp) ?? 0,
    archived_at: null,
  };
}

/** The person stays in the table (for the name on old sales) but cannot sign in: no hash. */
function removedStaff(id: string, old: StaffRow | undefined, stamp: string): StaffRow {
  return {
    id,
    display_name: old?.display_name ?? "",
    role: old?.role ?? "cashier",
    pin_hash: "",
    pin_length: old?.pin_length ?? 4,
    permissions: [],
    discount_limit_bp: 0,
    archived_at: stamp,
  };
}
