// What the attendance screen writes: the staff member's status changes on this tablet at once and one mutation goes
// to the outbox in the same local transaction (packages/sync rule 1). The server records the tablet's time (the
// mutation's created_at) next to the time it received it.

import { uuidv7 } from "@pos/sync";
import type { ModuleHost } from "../../cashier/module-host.svelte";
import { STATUS_TABLE, type StatusRow } from "./rows.js";
import { type ClockKind, statusAfter } from "./view.js";

export const CLOCK = "staff.attendance.clock" as const;

/** Clock in or out (or start or end a break) as the staff member signed in on this tablet. */
export async function clock(
  host: ModuleHost,
  current: StatusRow | undefined,
  kind: ClockKind,
  now: Date = new Date(),
  /** Whole metres from this tablet to its outlet, measured on the tablet; omit when not checked (location.ts). */
  distanceM?: number | null,
): Promise<StatusRow> {
  const session = await host.session();
  if (!session) throw new Error("Belum ada kasir yang masuk.");
  const next: StatusRow = {
    id: session.membership_id,
    name: current?.name ?? session.display_name,
    status: statusAfter(kind),
    since: now.toISOString(),
    shift_start: current?.shift_start ?? null,
    shift_end: current?.shift_end ?? null,
    archived_at: null,
  };
  await host.store.write({
    puts: [{ table: STATUS_TABLE, row: next }],
    mutations: [
      {
        type: CLOCK,
        actor_id: session.membership_id,
        payload: {
          event_id: uuidv7(),
          kind,
          ...(distanceM == null ? {} : { distance_m: distanceM }),
        },
      },
    ],
  });
  host.kick();
  return next;
}
