// The local copy of the three sync entities of the module loyalty.promo (docs/specs/modules/loyalty-promo.md):
// `loyalty_program` (rules and tiers, one record), `loyalty_promo` and `loyalty_balance` (points of a customer, id =
// customer id). Pure: no storage, no screen. The core imports only this file (the store opens the tables,
// `modules/apply.ts` writes them); the components of the module load lazily.

import type { LoyaltyRules, LoyaltyTier, PromoRule } from "@pos/contracts";
import { DEFAULT_RULES } from "@pos/contracts";
import type { Change, LocalStore, Row } from "@pos/sync";

export const LOYALTY_KEY = "loyalty.promo";
export const PROGRAM_TABLE = "loyalty_program";
export const PROMOS_TABLE = "loyalty_promos";
export const BALANCES_TABLE = "loyalty_balances";
export const LOYALTY_TABLES = [PROGRAM_TABLE, PROMOS_TABLE, BALANCES_TABLE];
/** Mutation type of the module (offline-sync.md). */
export const REDEEM_MUTATION = "loyalty.redeem" as const;

type Data = Record<string, unknown>;
const isData = (v: unknown): v is Data => typeof v === "object" && v !== null && !Array.isArray(v);
const text = (v: unknown): string | null => (typeof v === "string" && v !== "" ? v : null);
const int = (v: unknown): number | null => (typeof v === "number" && Number.isSafeInteger(v) ? v : null);

/** Reason prefix of a free reward line (PAR-12): `modul:hadiah:<reward id>`, a 100% line discount. */
export const REWARD_PREFIX = "modul:hadiah:";
export const rewardReason = (id: string): string => `${REWARD_PREFIX}${id}`;

/** An item points can buy: the variant (and its product, from the catalog) and the cost per unit. */
export interface RewardRow {
  id: string;
  name: string;
  variant_id: string;
  product_id: string;
  points_cost: number;
}

export interface ProgramRow extends Row {
  rules: LoyaltyRules;
  tiers: (LoyaltyTier & { id: string })[];
  rewards: RewardRow[];
}

export interface BalanceRow extends Row {
  points: number;
  lifetime_points: number;
  /** False: the owner switched the member off, so no points or rewards are offered. */
  active: boolean;
}

export type PromoRow = Row & PromoRule & { archived_at?: string | null };

/** The `loyalty_program` entity as a row; null when it cannot be read safely. */
export function readProgram(id: string, d: unknown): ProgramRow | null {
  if (!isData(d)) return null;
  const earnAmount = int(d.earn_amount);
  const earnPoints = int(d.earn_points);
  const value = int(d.redeem_value);
  const min = int(d.redeem_min_points);
  const max = int(d.redeem_max_bp);
  if ([earnAmount, earnPoints, value, min, max].some((n) => n === null)) return null;
  const tiers: ProgramRow["tiers"] = [];
  if (Array.isArray(d.tiers)) {
    for (const t of d.tiers) {
      if (!isData(t)) continue;
      const tid = text(t.id);
      const name = text(t.name);
      const minPoints = int(t.min_points);
      const mult = int(t.earn_multiplier_bp);
      if (tid && name && minPoints !== null && mult !== null)
        tiers.push({ id: tid, name, min_points: minPoints, earn_multiplier_bp: mult });
    }
  }
  const rewards: RewardRow[] = [];
  if (Array.isArray(d.rewards)) {
    for (const r of d.rewards) {
      if (!isData(r)) continue;
      const rid = text(r.id);
      const name = text(r.name);
      const variant = text(r.variant_id);
      const product = text(r.product_id);
      const cost = int(r.points_cost);
      if (rid && name && variant && product && cost !== null && cost > 0)
        rewards.push({ id: rid, name, variant_id: variant, product_id: product, points_cost: cost });
    }
  }
  return {
    id,
    rewards,
    rules: {
      earn_amount: earnAmount as number,
      earn_points: earnPoints as number,
      redeem_value: value as number,
      redeem_min_points: min as number,
      redeem_max_bp: max as number,
    },
    tiers,
  };
}

/** The `loyalty_promo` entity as a row. */
export function readPromo(id: string, d: unknown): PromoRow | null {
  if (!isData(d)) return null;
  const name = text(d.name);
  const days = int(d.days_mask);
  const minSubtotal = int(d.min_subtotal);
  const value = int(d.reward_value);
  const scope = d.scope === "order" || d.scope === "items" ? d.scope : null;
  const kind = d.reward_kind === "percent" || d.reward_kind === "amount" ? d.reward_kind : null;
  if (!name || days === null || minSubtotal === null || value === null || !scope || !kind) return null;
  return {
    id,
    name,
    active: d.active === true,
    starts_on: text(d.starts_on),
    ends_on: text(d.ends_on),
    days_mask: days,
    start_minute: int(d.start_minute),
    end_minute: int(d.end_minute),
    min_subtotal: minSubtotal,
    members_only: d.members_only === true,
    scope,
    category_id: text(d.category_id),
    product_id: text(d.product_id),
    reward_kind: kind,
    reward_value: value,
    archived_at: null,
  };
}

/** The `loyalty_balance` entity as a row. */
export function readBalance(id: string, d: unknown): BalanceRow | null {
  if (!isData(d)) return null;
  const points = int(d.points);
  const lifetime = int(d.lifetime_points);
  return points === null || lifetime === null
    ? null
    : { id, points, lifetime_points: lifetime, active: d.active !== false };
}

/** "unknown": not an entity of this module, "bad": a malformed row (skipped), "ok": applied. */
export async function applyLoyaltyChange(
  store: LocalStore,
  c: Change,
  id: string,
  data: Data | null,
  stamp: string,
  put: (table: string, row: Row) => void,
): Promise<"unknown" | "bad" | "ok"> {
  const table =
    c.entity === "loyalty_program"
      ? PROGRAM_TABLE
      : c.entity === "loyalty_promo"
        ? PROMOS_TABLE
        : c.entity === "loyalty_balance"
          ? BALANCES_TABLE
          : null;
  if (!table) return "unknown";
  if (c.op === "archive") {
    // A promo the owner archived leaves the till; a balance or program never archives, but stay safe.
    put(table, { ...((await store.get(table, id)) ?? { id }), id, active: false, archived_at: stamp });
    return "ok";
  }
  const row =
    table === PROGRAM_TABLE
      ? readProgram(id, data)
      : table === PROMOS_TABLE
        ? readPromo(id, data)
        : readBalance(id, data);
  if (!row) return "bad";
  put(table, row);
  return "ok";
}

export { DEFAULT_RULES };
