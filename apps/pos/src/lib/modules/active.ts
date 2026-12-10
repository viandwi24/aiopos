// Which modules are on for this business, as the tablet knows it: the server's `business_module` entity
// (docs/architecture/offline-sync.md section 4) kept in a local table. A module that is archived, or whose trial
// ended on the device clock, is off. The registry shows a module's slots only while its id is in the set.

import type { LocalStore, Row } from "@pos/sync";
import type { ModuleRegistry } from "@pos/ui/modules";

export const MODULES_TABLE = "business_modules";

/** `{id, key, trial_ends_at}`; `trial_ends_at` is null for a paid module. */
export function moduleRow(id: string, d: Record<string, unknown>): Row | null {
  const key = typeof d.key === "string" && d.key !== "" ? d.key : null;
  if (!key) return null;
  const trial = typeof d.trial_ends_at === "string" && d.trial_ends_at !== "" ? d.trial_ends_at : null;
  return { id, key, trial_ends_at: trial, archived_at: null };
}

export function activeModuleIds(rows: ReadonlyArray<Row>, now: Date): string[] {
  const out: string[] = [];
  for (const r of rows) {
    if (r.archived_at || typeof r.key !== "string") continue;
    const trial = typeof r.trial_ends_at === "string" ? Date.parse(r.trial_ends_at) : null;
    if (trial !== null && !Number.isNaN(trial) && trial <= now.getTime()) continue;
    out.push(r.key);
  }
  return out;
}

/** Read the table and tell the registry. Safe to call after every pull; a failure leaves the slots as they were. */
export async function syncRegistry(
  store: LocalStore,
  registry: ModuleRegistry,
  now: () => Date = () => new Date(),
): Promise<void> {
  try {
    registry.setActive(activeModuleIds(await store.list(MODULES_TABLE), now()));
  } catch {
    // no table yet (an old database) or a read error: keep what is shown
  }
}
