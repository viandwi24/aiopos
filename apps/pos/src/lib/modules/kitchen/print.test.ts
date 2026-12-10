import { describe, expect, test } from "bun:test";
import { MockPrinter } from "@pos/ui/print";
import { clock, printTicket, ticketData } from "./print.js";
import type { TicketRow } from "./rows.js";

const t: TicketRow = {
  id: "t1",
  station_id: "s1",
  order_id: "o1",
  order_number: "KMG-0001",
  label: "Meja 7",
  order_type: "takeaway",
  status: "new",
  resend: false,
  created_at: "2026-12-09T07:05:00Z",
  ready_at: null,
  lines: [{ order_line_id: "l1", name: "Es teh", qty: "2.000", note: "", options: "Less sugar" }],
  archived_at: null,
};

describe("kitchen ticket data", () => {
  test("words for the order type, local time, options kept, banner for resend and addition", () => {
    const d = ticketData(t, { name: "Bar" }, "Asia/Jakarta");
    expect(d.station).toBe("Bar");
    expect(d.orderType).toBe("Bawa pulang");
    expect(d.at).toBe("14:05");
    expect(d.lines).toEqual([{ name: "Es teh", qty: "2.000", options: "Less sugar" }]);
    expect(d.banner).toBeUndefined();
    expect(ticketData({ ...t, resend: true }, undefined, "Asia/Jakarta").banner).toBe("KIRIM ULANG");
    expect(ticketData(t, undefined, "Asia/Jakarta", true).banner).toBe("TAMBAHAN");
  });

  test("clock of a bad date is empty", () => {
    expect(clock("x", "Asia/Jakarta")).toBe("");
  });
});

describe("printing", () => {
  const data = ticketData(t, { name: "Bar" }, "Asia/Jakarta");

  test("no printer: says so, throws nothing", async () => {
    expect(await printTicket(() => undefined, data)).toBe("no_printer");
  });

  test("a printer gets one job that starts with ESC @", async () => {
    const printer = new MockPrinter({ columns: 32 });
    expect(await printTicket(() => printer, data)).toBe("printed");
    expect(printer.jobs).toBe(1);
    expect([...printer.bytes.slice(0, 2)]).toEqual([0x1b, 0x40]);
    expect(printer.preview).toContain("2x Es teh");
  });

  test("a printer that is off is a failure, not an exception", async () => {
    const printer = new MockPrinter({ columns: 32 });
    printer.setOffline(true);
    expect(await printTicket(() => printer, data)).toBe("failed");
  });
});
