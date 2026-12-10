// What the kitchen screen writes: the ticket changes on this tablet at once and the change goes to the outbox in the
// same local transaction (packages/sync rule 1). The server applies it when the tablet is online.

import { uuidv7 } from "@pos/sync";
import type { ModuleHost } from "../../cashier/module-host.svelte";
import { actorId } from "./host.js";
import { TICKETS_TABLE, type TicketRow, type TicketStatus } from "./rows.js";

export const TICKET_STATUS = "fnb.kitchen.ticket_status" as const;
export const RESEND = "fnb.kitchen.resend" as const;

async function actor(host: ModuleHost): Promise<string> {
  const id = await actorId(host);
  if (!id) throw new Error("Belum ada kasir yang masuk.");
  return id;
}

/** `ready`, `done`, or `new` ("Batal siap"). */
export async function setTicketStatus(
  host: ModuleHost,
  t: TicketRow,
  status: TicketStatus,
): Promise<TicketRow> {
  const actor_id = await actor(host);
  const at = new Date().toISOString();
  const next: TicketRow = {
    ...t,
    status,
    ready_at: status === "ready" ? at : status === "new" ? null : t.ready_at,
    archived_at: status === "done" ? at : null,
  };
  await host.store.write({
    puts: [{ table: TICKETS_TABLE, row: next }],
    mutations: [{ type: TICKET_STATUS, actor_id, payload: { ticket_id: t.id, status } }],
  });
  host.kick();
  return next;
}

/** One line of a saved order goes to the kitchen again, as a ticket of its own (id made here, so a resend is safe). */
export async function resendLine(host: ModuleHost, orderLineId: string): Promise<void> {
  const actor_id = await actor(host);
  await host.store.write({
    mutations: [{ type: RESEND, actor_id, payload: { ticket_id: uuidv7(), order_line_id: orderLineId } }],
  });
  host.kick();
}
