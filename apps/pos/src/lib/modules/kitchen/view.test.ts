import { describe, expect, test } from "bun:test";
import type { StationRow, TicketRow } from "./rows.js";
import {
  board,
  elapsedSeconds,
  formatElapsed,
  isAddition,
  liveStations,
  urgency,
  waitingByStation,
} from "./view.js";

const NOW = new Date("2026-12-09T05:00:00.000Z");
const ago = (min: number): string => new Date(NOW.getTime() - min * 60_000).toISOString();

const ticket = (id: string, over: Partial<TicketRow> = {}): TicketRow => ({
  id,
  station_id: "s1",
  order_id: "o1",
  order_number: "KMG-0001",
  label: "",
  order_type: "dine_in",
  status: "new",
  resend: false,
  created_at: ago(5),
  ready_at: null,
  lines: [{ order_line_id: "l1", name: "Nasi goreng", qty: "1.000", note: "", options: "" }],
  archived_at: null,
  ...over,
});

const station = (id: string, name: string, sort = 0, over: Partial<StationRow> = {}): StationRow => ({
  id,
  name,
  printer_name: "",
  auto_print: false,
  late_after_min: 15,
  is_default: false,
  sort,
  category_ids: [],
  archived_at: null,
  ...over,
});

describe("waiting time", () => {
  test("elapsed seconds never go negative, and a bad date is zero", () => {
    expect(elapsedSeconds(ago(2), NOW)).toBe(120);
    expect(elapsedSeconds(new Date(NOW.getTime() + 5000).toISOString(), NOW)).toBe(0);
    expect(elapsedSeconds("nonsense", NOW)).toBe(0);
  });

  test("yellow from the station's limit, red from twice the limit", () => {
    expect(urgency(14 * 60 + 59, 15)).toBe("ok");
    expect(urgency(15 * 60, 15)).toBe("late");
    expect(urgency(29 * 60, 15)).toBe("late");
    expect(urgency(30 * 60, 15)).toBe("very_late");
    expect(urgency(60, 1)).toBe("late");
  });

  test("clock text", () => {
    expect(formatElapsed(0)).toBe("0:00");
    expect(formatElapsed(452)).toBe("7:32");
    expect(formatElapsed(3909)).toBe("1:05:09");
  });
});

describe("board", () => {
  test("oldest first, ready apart, archived and other stations left out", () => {
    const all = [
      ticket("c", { created_at: ago(1) }),
      ticket("a", { created_at: ago(9) }),
      ticket("r", { status: "ready", ready_at: ago(2) }),
      ticket("gone", { archived_at: ago(0) }),
      ticket("bar", { station_id: "s2", created_at: ago(7) }),
    ];
    const everything = board(all, null, NOW);
    expect(everything.waiting.map((t) => t.id)).toEqual(["a", "bar", "c"]);
    expect(everything.ready.map((t) => t.id)).toEqual(["r"]);
    expect(board(all, "s2", NOW).waiting.map((t) => t.id)).toEqual(["bar"]);
  });

  test("a ticket ready for over an hour is hidden", () => {
    const all = [
      ticket("old", { status: "ready", ready_at: ago(61) }),
      ticket("fresh", { status: "ready", ready_at: ago(59) }),
    ];
    expect(board(all, null, NOW).ready.map((t) => t.id)).toEqual(["fresh"]);
  });

  test("a stub row from an archive for a ticket never seen is not shown", () => {
    const stub = { id: "x", archived_at: ago(0) } as unknown as TicketRow;
    expect(board([stub], null, NOW)).toEqual({ waiting: [], ready: [] });
  });

  test("tab counts count new tickets per station", () => {
    const counts = waitingByStation([
      ticket("1"),
      ticket("2"),
      ticket("3", { station_id: "s2" }),
      ticket("4", { status: "ready" }),
    ]);
    expect(counts.get("s1")).toBe(2);
    expect(counts.get("s2")).toBe(1);
  });
});

describe("stations and additions", () => {
  test("stations in the owner's order without the archived", () => {
    const list = liveStations([
      station("b", "Bar", 2),
      station("a", "Dapur", 1),
      station("z", "Lama", 0, { archived_at: "x" }),
    ]);
    expect(list.map((s) => s.name)).toEqual(["Dapur", "Bar"]);
  });

  test("a later ticket of the same order is an addition; a resend never is", () => {
    const first = ticket("1", { created_at: ago(10) });
    const more = ticket("2", { created_at: ago(3) });
    const again = ticket("3", { created_at: ago(1), resend: true });
    const all = [first, more, again];
    expect(isAddition(first, all)).toBe(false);
    expect(isAddition(more, all)).toBe(true);
    expect(isAddition(again, all)).toBe(false);
    expect(isAddition(ticket("4", { order_id: "other" }), all)).toBe(false);
  });
});
