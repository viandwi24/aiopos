import { beforeEach, describe, expect, test } from "bun:test";
import type { LocalStore } from "@pos/sync";
import { IDBFactory } from "fake-indexeddb";
import type { ModuleHost } from "../../cashier/module-host.svelte";
import { META } from "../../cashier/repository";
import { openCashierStore } from "../../cashier/store";
import { RESEND, resendLine, setTicketStatus, TICKET_STATUS } from "./actions.js";
import { TICKETS_TABLE, type TicketRow } from "./rows.js";

let store: LocalStore;
let kicks = 0;
let host: ModuleHost;

const ticket: TicketRow = {
  id: "0193a6f2-6000-7000-8000-0000000000a1",
  station_id: "s1",
  order_id: "o1",
  order_number: "KMG-0001",
  label: "",
  order_type: "dine_in",
  status: "new",
  resend: false,
  created_at: "2026-12-09T04:55:00Z",
  ready_at: null,
  lines: [{ order_line_id: "l1", name: "Nasi goreng", qty: "1.000", note: "", options: "" }],
  archived_at: null,
};

beforeEach(async () => {
  store = await openCashierStore(new IDBFactory());
  kicks = 0;
  await store.write({ puts: [{ table: TICKETS_TABLE, row: ticket }] });
  await store.setMeta(META.session, { membership_id: "m1", display_name: "Sari" });
  host = {
    store,
    state: () => ({}) as never,
    syncTick: () => 0,
    session: async () => store.getMeta(META.session),
    openBill: async () => "ok",
    kick: () => {
      kicks++;
    },
  };
});

describe("kitchen writes", () => {
  test("ready changes the ticket here and queues one mutation in the same write", async () => {
    const next = await setTicketStatus(host, ticket, "ready");
    expect(next.status).toBe("ready");
    expect((await store.get<TicketRow>(TICKETS_TABLE, ticket.id))?.status).toBe("ready");
    const out = await store.pendingMutations();
    expect(out).toHaveLength(1);
    expect(out[0]?.type).toBe(TICKET_STATUS);
    expect(out[0]?.actor_id).toBe("m1");
    expect(out[0]?.payload).toEqual({ ticket_id: ticket.id, status: "ready" });
    expect(kicks).toBe(1);
  });

  test("done takes the ticket off the screen, undo-ready puts it back", async () => {
    const ready = await setTicketStatus(host, ticket, "ready");
    const back = await setTicketStatus(host, ready, "new");
    expect(back.status).toBe("new");
    expect(back.ready_at).toBeNull();
    const done = await setTicketStatus(host, back, "done");
    expect(done.archived_at).not.toBeNull();
  });

  test("resend queues a mutation with a new ticket id and writes nothing else", async () => {
    await resendLine(host, "l1");
    await resendLine(host, "l1");
    const out = await store.pendingMutations();
    expect(out.map((m) => m.type)).toEqual([RESEND, RESEND]);
    const ids = out.map((m) => (m.payload as { ticket_id: string }).ticket_id);
    expect(new Set(ids).size).toBe(2);
    expect(await store.count(TICKETS_TABLE)).toBe(1);
  });

  test("nobody signed in: nothing is written", async () => {
    await store.setMeta(META.session, null);
    await expect(setTicketStatus(host, ticket, "ready")).rejects.toThrow();
    expect(await store.outboxSize()).toBe(0);
  });
});
