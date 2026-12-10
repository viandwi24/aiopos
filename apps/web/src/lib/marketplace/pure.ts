// Pure rules of the Marketplace page (docs/specs/modules/sales-marketplace.md): the stock buffer as typed and the one
// status a listing shows. No screen, no network. Quantities are whole units, money whole rupiah.

export const MAX_BUFFER = 1_000_000;

/** The stock buffer as typed: a whole number 0 to 1.000.000; empty is 0; null when invalid. */
export function parseBuffer(raw: string): number | null {
  const t = raw.trim();
  if (t === "") return 0;
  if (!/^\d{1,7}$/.test(t)) return null;
  const n = Number(t);
  return n <= MAX_BUFFER ? n : null;
}

export interface ListingState {
  variant: { track_stock: boolean } | null;
  sync_enabled: boolean;
  push_status: "never" | "ok" | "failed";
  pending: boolean;
  dead: boolean;
}

export type ListingTone = "ok" | "wait" | "fail" | "idle";

/** The single status of a listing, most important first: what stops the sync, then what it did last. */
export function listingStatus(l: ListingState): {
  key: "unmapped" | "untracked" | "paused" | "dead" | "failed" | "waiting" | "ok" | "never";
  tone: ListingTone;
} {
  if (l.variant === null) return { key: "unmapped", tone: "idle" };
  if (!l.variant.track_stock) return { key: "untracked", tone: "idle" };
  if (!l.sync_enabled) return { key: "paused", tone: "idle" };
  if (l.dead) return { key: "dead", tone: "fail" };
  if (l.push_status === "failed") return { key: "failed", tone: "fail" };
  if (l.pending) return { key: "waiting", tone: "wait" };
  if (l.push_status === "ok") return { key: "ok", tone: "ok" };
  return { key: "never", tone: "idle" };
}

/** How many unmapped listings carry an equal-SKU suggestion (the "Petakan otomatis" button shows it). */
export function suggestionCount(list: ReadonlyArray<{ variant: unknown; suggestion: unknown }>): number {
  return list.filter((l) => l.variant === null && l.suggestion !== null).length;
}

/** The quantity the marketplace sees: whole units on hand minus the buffer, never below zero. */
export function available(onHandWhole: number, buffer: number): number {
  return Math.max(0, Math.floor(onHandWhole) - buffer);
}
