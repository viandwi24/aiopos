// The local copy of the sync entities of the module retail.imei (docs/specs/modules/retail-imei.md): `imei_variant`
// (a variant that is serialized; id = variant id) and `imei_unit` (a unit this outlet may sell; id = unit id). Pure:
// no storage, no screen. The core imports only this file (the store opens the tables, `modules/apply.ts` writes them);
// the components of the module load lazily.

import type { Change, LocalStore, Row } from "@pos/sync";

export const IMEI_KEY = "retail.imei";
export const IMEI_VARIANT_TABLE = "imei_variant";
export const IMEI_UNIT_TABLE = "imei_unit";
export const IMEI_TABLES = [IMEI_VARIANT_TABLE, IMEI_UNIT_TABLE];
/** Mutation type of the module (offline-sync.md). */
export const LINES_MUTATION = "retail.imei.lines" as const;

type Data = Record<string, unknown>;
const isData = (v: unknown): v is Data => typeof v === "object" && v !== null && !Array.isArray(v);
const text = (v: unknown): string | null => (typeof v === "string" && v !== "" ? v : null);

export type ImeiKind = "imei" | "serial";

export interface ImeiVariantRow extends Row {
  kind: ImeiKind;
  archived_at?: string | null;
}

export interface ImeiUnitRow extends Row {
  variant_id: string;
  serial: string;
  archived_at?: string | null;
}

/** The `imei_variant` entity as a row; null when it cannot be read safely. */
export function readImeiVariant(id: string, d: unknown): ImeiVariantRow | null {
  if (!isData(d)) return null;
  const kind = d.kind === "imei" || d.kind === "serial" ? d.kind : null;
  return kind ? { id, kind, archived_at: null } : null;
}

/** The `imei_unit` entity as a row; null when it cannot be read safely. */
export function readImeiUnit(id: string, d: unknown): ImeiUnitRow | null {
  if (!isData(d)) return null;
  const variant = text(d.variant_id);
  const serial = text(d.serial);
  return variant && serial ? { id, variant_id: variant, serial, archived_at: null } : null;
}

/** "unknown": not an entity of this module, "bad": a malformed row (skipped), "ok": applied. */
export async function applyImeiChange(
  store: LocalStore,
  c: Change,
  id: string,
  data: Data | null,
  stamp: string,
  put: (table: string, row: Row) => void,
): Promise<"unknown" | "bad" | "ok"> {
  if (c.entity !== "imei_variant" && c.entity !== "imei_unit") return "unknown";
  const table = c.entity === "imei_variant" ? IMEI_VARIANT_TABLE : IMEI_UNIT_TABLE;
  if (c.op === "archive") {
    // The variant is no longer serialized, or the unit was sold: it leaves the till's list. The row stays archived.
    const old = await store.get(table, id);
    put(table, { ...(old ?? { id }), id, archived_at: stamp });
    return "ok";
  }
  const row = c.entity === "imei_variant" ? readImeiVariant(id, data) : readImeiUnit(id, data);
  if (!row) return "bad";
  put(table, row);
  return "ok";
}
