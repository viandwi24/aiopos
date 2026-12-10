// The 16 shop kinds (spec "Jenis toko") and the preset each one derives. A kind always derives one preset;
// presets do not grow. Keys are stored in the progress, never labels.

import type { BusinessSubtype, SellingWay } from "./types.js";
import type { Preset } from "./types-plan.js";

export interface SubtypeInfo {
  key: BusinessSubtype;
  preset: Preset;
  /** Message path (see `setupText`). */
  labelKey: string;
  /** Illustration key in docs/design/illustrations.md. */
  art: string;
  /** Chips pre-checked in step 3 ("Cara jual bawaan"). */
  defaultSelling: SellingWay[];
}

const DINE_TAKE: SellingWay[] = ["dine_in", "takeaway"];

function info(key: BusinessSubtype, preset: Preset, defaultSelling: SellingWay[] = []): SubtypeInfo {
  return {
    key,
    preset,
    labelKey: `setup.subtypes.${key}`,
    art: `type-${key.replaceAll("_", "-")}`,
    defaultSelling,
  };
}

export const SUBTYPES: readonly SubtypeInfo[] = [
  info("warung_makan", "fnb", DINE_TAKE),
  info("kafe", "fnb", DINE_TAKE),
  info("restoran", "fnb", DINE_TAKE),
  info("jajanan", "fnb", ["takeaway"]),
  info("kue_roti", "fnb", ["takeaway"]),
  info("kelontong", "retail"),
  info("grosir", "retail"),
  info("fashion", "retail"),
  info("elektronik", "retail"),
  info("kecantikan", "retail"),
  info("toko_online", "retail"),
  info("salon", "service"),
  info("laundry", "service"),
  info("bengkel", "service"),
  info("jasa_lain", "service"),
  info("lainnya", "other"),
];

const BY_KEY = new Map(SUBTYPES.map((s) => [s.key, s]));

export function subtypeInfo(subtype: BusinessSubtype): SubtypeInfo {
  const found = BY_KEY.get(subtype);
  if (!found) throw new Error(`unknown subtype ${subtype}`);
  return found;
}

export function presetOf(subtype: BusinessSubtype): Preset {
  return subtypeInfo(subtype).preset;
}

export function defaultSelling(subtype: BusinessSubtype): SellingWay[] {
  return [...subtypeInfo(subtype).defaultSelling];
}

/** Kinds of the preset chosen at sign-up first (stable order inside each part); "Jenis lain" shows the rest. */
export function orderedSubtypes(registerPreset?: Preset): SubtypeInfo[] {
  if (!registerPreset) return [...SUBTYPES];
  return [
    ...SUBTYPES.filter((s) => s.preset === registerPreset),
    ...SUBTYPES.filter((s) => s.preset !== registerPreset),
  ];
}

/** Chips of step 3 for a preset. Dine in and takeaway only make sense for food and drink. */
export function sellingOptions(preset: Preset): SellingWay[] {
  const common: SellingWay[] = ["delivery_own", "delivery_apps", "online_store", "marketplace", "wholesale"];
  return preset === "fnb" ? ["dine_in", "takeaway", ...common] : common;
}
