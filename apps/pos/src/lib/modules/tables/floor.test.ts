import { describe, expect, test } from "bun:test";
import type { Mutation } from "@pos/sync";
import { type Drafts, withDraft } from "./drafts";
import { groupByArea, overlay, pendingSets, statusOf, tableLabel, tablesOfBill, toggleJoined } from "./floor";
import { readTable, SET_TABLES, type TableRow } from "./rows";

const row = (id: string, name: string, extra: Partial<TableRow> = {}): TableRow => ({
  id,
  name,
  area_id: null,
  area_name: null,
  seats: null,
  sort: 0,
  bills: [],
  archived_at: null,
  ...extra,
});
const mut = (order_id: string, table_ids: string[]): Mutation =>
  ({ type: SET_TABLES, payload: { order_id, table_ids } }) as unknown as Mutation;

describe("readTable", () => {
  test("reads the entity and refuses a nameless one", () => {
    const t = readTable("t1", {
      name: "Meja 1",
      area_id: "a1",
      area_name: "Teras",
      seats: 4,
      sort: 2,
      bills: [{ order_id: "o1", role: "joined" }, { order_id: "" }, "x"],
    });
    expect(t).toMatchObject({ id: "t1", name: "Meja 1", area_name: "Teras", seats: 4, sort: 2 });
    expect(t?.bills).toEqual([{ order_id: "o1", role: "joined" }]);
    expect(readTable("t2", { name: "" })).toBeNull();
    expect(readTable("t3", null)).toBeNull();
  });
});

describe("overlay", () => {
  const tables = [
    row("t1", "Meja 1", { bills: [{ order_id: "o1", role: "main" }] }),
    row("t2", "Meja 2"),
    row("t3", "Meja 3"),
  ];

  test("a table with an open bill is occupied, the rest are free", () => {
    const f = overlay(tables, [], new Set(["o1"]));
    expect(f.map((t) => statusOf(t))).toEqual(["occupied", "free", "free"]);
  });

  test("a bill that is not open any more frees its table at once", () => {
    expect(statusOf(overlay(tables, [], new Set())[0] as never)).toBe("free");
  });

  test("a waiting move leaves the old table and takes the new one", () => {
    const f = overlay(tables, pendingSets([mut("o1", ["t2"])]), new Set(["o1"]));
    expect(f.map((t) => t.bills.length)).toEqual([0, 1, 0]);
  });

  test("a waiting join makes the first table main and the others joined", () => {
    const f = overlay(tables, pendingSets([mut("o1", ["t2", "t3"])]), new Set(["o1"]));
    expect(f[1]?.bills).toEqual([{ order_id: "o1", role: "main" }]);
    expect(f[2]?.bills).toEqual([{ order_id: "o1", role: "joined" }]);
    expect(f[0]?.bills).toEqual([]);
  });

  test("the later waiting set wins and an empty list clears the bill", () => {
    const f = overlay(tables, pendingSets([mut("o1", ["t2"]), mut("o1", [])]), new Set(["o1"]));
    expect(f.every((t) => t.bills.length === 0)).toBe(true);
  });

  test("a table can hold two bills", () => {
    const f = overlay(tables, pendingSets([mut("o2", ["t1"])]), new Set(["o1", "o2"]));
    expect(f[0]?.bills.map((b) => b.order_id)).toEqual(["o1", "o2"]);
  });

  test("archived tables are left out and tables are ordered by sort then name", () => {
    const f = overlay(
      [
        row("a", "B", { sort: 1 }),
        row("b", "A", { sort: 1 }),
        row("c", "Z", { archived_at: "x" }),
        row("d", "Q", { sort: 0 }),
      ],
      [],
      new Set(),
    );
    expect(f.map((t) => t.id)).toEqual(["d", "b", "a"]);
  });

  test("the outbox keeps only the module's own mutations", () => {
    const other = { type: "order.save_open", payload: {} } as unknown as Mutation;
    expect(
      pendingSets([other, mut("o1", ["t1"]), { type: SET_TABLES, payload: {} } as unknown as Mutation]),
    ).toEqual([{ order_id: "o1", table_ids: ["t1"] }]);
  });
});

describe("floor helpers", () => {
  test("areas come in order of their first table, without an area last", () => {
    const f = overlay(
      [
        row("a", "M1", { sort: 0 }),
        row("b", "M2", { sort: 1, area_id: "x", area_name: "Teras" }),
        row("c", "M3", { sort: 2, area_id: "y", area_name: "Lantai 2" }),
      ],
      [],
      new Set(),
    );
    expect(groupByArea(f).map((g) => g.name)).toEqual(["Teras", "Lantai 2", null]);
  });

  test("tablesOfBill puts the main table first and tableLabel joins the names", () => {
    const f = overlay(
      [row("t1", "Meja 1"), row("t2", "Meja 2")],
      pendingSets([mut("o1", ["t2", "t1"])]),
      new Set(["o1"]),
    );
    expect(tablesOfBill(f, "o1").map((t) => t.name)).toEqual(["Meja 2", "Meja 1"]);
    expect(tableLabel(["Meja 2", "Meja 1"])).toBe("Meja 2 + Meja 1");
    expect(tableLabel(["x".repeat(150), "y".repeat(150)]).length).toBe(200);
  });

  test("joining adds and removes a table and stops at six", () => {
    expect(toggleJoined(["a"], "b")).toEqual(["a", "b"]);
    expect(toggleJoined(["a", "b"], "a")).toEqual(["b"]);
    const six = ["1", "2", "3", "4", "5", "6"];
    expect(toggleJoined(six, "7")).toEqual(six);
  });
});

describe("drafts", () => {
  test("setting and clearing a draft, and keeping only the newest ones", () => {
    let d: Drafts = {};
    d = withDraft(d, "c1", ["t1"]);
    expect(d).toEqual({ c1: ["t1"] });
    expect(withDraft(d, "c1", [])).toEqual({});
    for (let i = 0; i < 40; i++) d = withDraft(d, `x${i}`, ["t"]);
    expect(Object.keys(d).length).toBe(30);
    expect(d.x39).toEqual(["t"]);
    expect(d.c1).toBeUndefined();
  });
});
