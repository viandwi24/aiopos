// The table "Peta jenis toko ke modul" of the spec, one row per shop kind. Preselect and offer are listed;
// everything not listed is "hide" (the `hidden` lists mirror the spec column and are checked by tests).
// Conditions ("(jika X)") are per kind, so they live here and not on the module.
import type { BusinessSubtype, Fit, SellingWay, TeamSize } from "./types.js";

export interface Condition {
  /** Any of these selling ways must be answered. */
  selling?: SellingWay[];
  /** Any of these team sizes must be answered. */
  team?: TeamSize[];
}

export type FitEntry = string | { key: string; if: Condition };

export interface FitRow {
  preselect: FitEntry[];
  offer: FitEntry[];
  hidden: string[];
}

const T = "fnb.tables";
const K = "fnb.kitchen";
const Q = "fnb.qr_order";
const R = "fnb.recipes";
const P = "inventory.purchasing";
const A = "finance.accounting";
const L = "loyalty.promo";
const B = "crm.broadcast";
const O = "sales.online_orders";
const M = "sales.marketplace";
const S = "sales.storefront";
const AT = "staff.attendance";
const C = "staff.commission";
const PT = "retail.price_types";
const U = "retail.units";
const I = "retail.imei";
const BU = "retail.bundles";
const D = "insights.daily_tally";

const FNB = [T, K, Q, R];
const RETAIL = [PT, U, I, BU];

const dine: Condition = { selling: ["dine_in"] };
const apps: Condition = { selling: ["delivery_apps"] };
const wholesale: Condition = { selling: ["wholesale"] };
const online: Condition = { selling: ["online_store"] };
const marketplace: Condition = { selling: ["marketplace"] };
const team: Condition = { team: ["small", "large"] };
const dineTeam: Condition = { selling: ["dine_in"], team: ["small", "large"] };

const when = (key: string, cond: Condition): FitEntry => ({ key, if: cond });

export const FIT_TABLE: Record<BusinessSubtype, FitRow> = {
  warung_makan: {
    preselect: [when(T, dine)],
    offer: [when(O, apps), R, P, L, when(K, dineTeam), when(AT, team), when(S, online)],
    hidden: [Q, ...RETAIL, M, C, A, B, D],
  },
  kafe: {
    preselect: [when(T, dine)],
    offer: [K, Q, R, L, when(O, apps), AT, P, B],
    hidden: [...RETAIL, M, C, A, D],
  },
  restoran: {
    preselect: [T, when(K, dine)],
    offer: [Q, R, P, A, L, AT, when(O, apps), B],
    hidden: [...RETAIL, M, C, D],
  },
  jajanan: {
    preselect: [],
    offer: [when(O, apps), L, BU, R, when(T, dine)],
    hidden: [K, Q, P, A, PT, U, I, M, C, D],
  },
  kue_roti: {
    preselect: [],
    offer: [BU, R, P, S, L, when(PT, wholesale), when(U, wholesale)],
    hidden: [T, K, Q, I, M, A, D],
  },
  kelontong: {
    preselect: [when(U, wholesale)],
    offer: [L, P, BU, PT, when(AT, team), when(O, apps)],
    hidden: [...FNB, I, C, M, A, D],
  },
  grosir: {
    preselect: [U, PT],
    offer: [P, A, S, M, when(AT, team), BU],
    hidden: [...FNB, I, C, D],
  },
  fashion: {
    preselect: [],
    offer: [
      L,
      BU,
      when(S, online),
      when(M, marketplace),
      when(C, team),
      when(AT, team),
      when(PT, wholesale),
      B,
    ],
    hidden: [...FNB, U, I, A, D],
  },
  elektronik: {
    preselect: [I],
    offer: [BU, P, M, S, when(C, team), L, A],
    hidden: [...FNB, U, D],
  },
  kecantikan: {
    preselect: [],
    offer: [L, B, BU, S, M, when(C, team), when(AT, team)],
    hidden: [...FNB, U, I, A, D],
  },
  toko_online: {
    preselect: [S],
    offer: [M, BU, B, L, P, when(U, wholesale)],
    hidden: [...FNB, I, AT, C, D],
  },
  salon: {
    preselect: [],
    offer: [when(C, team), when(AT, team), L, B, BU],
    hidden: [...FNB, U, I, M, P, A, D],
  },
  laundry: {
    preselect: [],
    offer: [L, B, when(AT, team), P, PT, A],
    hidden: [...FNB, I, M, BU, C, D],
  },
  bengkel: {
    preselect: [],
    offer: [P, when(C, team), when(AT, team), L, A],
    hidden: [...FNB, U, I, M, B, D],
  },
  jasa_lain: {
    preselect: [],
    offer: [when(AT, team), L, B, when(C, team), A],
    hidden: [...FNB, ...RETAIL, M, D],
  },
  lainnya: {
    preselect: [],
    offer: [L, P, when(AT, team), A, S],
    hidden: [...FNB, I, M, D],
  },
};

function entryKey(e: FitEntry): string {
  return typeof e === "string" ? e : e.key;
}

function find(entries: FitEntry[], key: string): FitEntry | undefined {
  return entries.find((e) => entryKey(e) === key);
}

/** Preselect, offer or hide of a module for a shop kind (before the answers of steps 2 and 3 are applied). */
export function fitOf(subtype: BusinessSubtype, moduleKey: string): Fit {
  const row = FIT_TABLE[subtype];
  if (find(row.preselect, moduleKey)) return "preselect";
  if (find(row.offer, moduleKey)) return "offer";
  return "hide";
}

/** The "(jika ...)" condition of a module for a shop kind, if the spec row has one. */
export function conditionOf(subtype: BusinessSubtype, moduleKey: string): Condition | undefined {
  const row = FIT_TABLE[subtype];
  const entry = find(row.preselect, moduleKey) ?? find(row.offer, moduleKey);
  return typeof entry === "object" ? entry.if : undefined;
}

/** `fit` field of a `ModuleSetup`, derived from the table so the table stays the single source. */
export function fitMapOf(moduleKey: string): Partial<Record<BusinessSubtype, Fit>> {
  const out: Partial<Record<BusinessSubtype, Fit>> = {};
  for (const subtype of Object.keys(FIT_TABLE) as BusinessSubtype[]) {
    const fit = fitOf(subtype, moduleKey);
    if (fit !== "hide") out[subtype] = fit;
  }
  return out;
}
