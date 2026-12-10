import { describe, expect, test } from "bun:test";
import type { Mutation, Row } from "@pos/sync";
import {
  addDays,
  type Customer,
  checkCustomer,
  checkDueDate,
  defaultDueDate,
  type Kasbon,
  newCustomerRows,
  normalizePhone,
  openKasbon,
  outstandingOf,
  overLimit,
  planRepayment,
  readCustomers,
  searchCustomers,
} from "./customers";

const rina: Customer = {
  id: "c-1",
  name: "Bu Rina",
  phone: "081234567890",
  note: null,
  receivable_limit: 100_000,
};
const anton: Customer = { id: "c-2", name: "Pak Anton", phone: null, note: null, receivable_limit: null };
const list = [rina, anton];

const kasbonRow = (id: string, due: string, outstanding: number, customer = "c-1"): Row => ({
  id,
  customer_id: customer,
  order_id: `o-${id}`,
  order_number: `KMG-K1-261201-000${id.slice(-1)}`,
  amount: outstanding,
  paid_amount: 0,
  outstanding,
  due_date: due,
  created_at: "2026-12-01T03:00:00Z",
  archived_at: null,
});

const mutation = (type: Mutation["type"], payload: unknown, seq = 1): Mutation =>
  ({
    mutation_id: `m-${seq}`,
    device_seq: seq,
    type,
    actor_id: "staff-1",
    payload,
    created_at: "2026-12-06T03:00:00Z",
  }) as unknown as Mutation;

describe("customers (CORE-30)", () => {
  test("phone numbers are kept like the server: digits from 0", () => {
    expect(normalizePhone("+62 812-3456-7890")).toBe("081234567890");
    expect(normalizePhone("62812345678")).toBe("0812345678");
    expect(normalizePhone("812 3456 7890")).toBe("081234567890");
    expect(normalizePhone("")).toBeNull();
    expect(normalizePhone("12")).toBe("invalid");
    expect(normalizePhone("abc")).toBe("invalid");
  });

  test("search by part of the name or of the number, in any spelling", () => {
    expect(searchCustomers(list, "rin").map((c) => c.id)).toEqual(["c-1"]);
    expect(searchCustomers(list, "PAK").map((c) => c.id)).toEqual(["c-2"]);
    expect(searchCustomers(list, "0812").map((c) => c.id)).toEqual(["c-1"]);
    expect(searchCustomers(list, "+62 812 34").map((c) => c.id)).toEqual(["c-1"]);
    expect(searchCustomers(list, "")).toHaveLength(2);
  });

  test("search through 5.000 customers stays well inside 300 ms (criterion CORE-30)", () => {
    const many = Array.from({ length: 5000 }, (_, i) => ({
      ...anton,
      id: `c-${i}`,
      name: `Pelanggan ${i}`,
      phone: `0812${String(i).padStart(8, "0")}`,
    }));
    const t = performance.now();
    for (let i = 0; i < 10; i++) searchCustomers(many, "4999");
    expect((performance.now() - t) / 10).toBeLessThan(300);
  });

  test("a new customer needs a name; the phone is optional, valid and not someone else's", () => {
    expect(checkCustomer({ name: " ", phone: "", note: "" }, list)).toBe("name_required");
    expect(checkCustomer({ name: "x".repeat(101), phone: "", note: "" }, list)).toBe("name_too_long");
    expect(checkCustomer({ name: "Dewi", phone: "123", note: "" }, list)).toBe("phone_invalid");
    expect(checkCustomer({ name: "Dewi", phone: "+62 812 3456 7890", note: "" }, list)).toBe("phone_taken");
    expect(checkCustomer({ name: "Dewi", phone: "", note: "" }, list)).toBeNull();
  });

  test("customer.upsert carries only what was filled, with the number as the server keeps it", () => {
    const { row, payload } = newCustomerRows("c-9", {
      name: "  Dewi   Lestari ",
      phone: "62811111111",
      note: "",
    });
    expect(payload).toEqual({ id: "c-9", name: "Dewi Lestari", phone: "0811111111" });
    expect(row).toMatchObject({ id: "c-9", name: "Dewi Lestari", receivable_limit: null });
    expect(newCustomerRows("c-8", { name: "Ani", phone: "", note: "" }).payload).toEqual({
      id: "c-8",
      name: "Ani",
    });
  });

  test("archived rows are not offered", () => {
    expect(readCustomers([{ ...rina, archived_at: "x" }, { ...anton }]).map((c) => c.id)).toEqual(["c-2"]);
  });
});

describe("kasbon (CORE-20)", () => {
  test("due date: not before today, at most two years on, a real date", () => {
    expect(checkDueDate("2026-12-13", "2026-12-06")).toBe("ok");
    expect(checkDueDate("2026-12-06", "2026-12-06")).toBe("ok");
    expect(checkDueDate("2026-12-05", "2026-12-06")).toBe("past");
    expect(checkDueDate("2028-12-06", "2026-12-06")).toBe("ok");
    expect(checkDueDate("2028-12-07", "2026-12-06")).toBe("too_far");
    expect(checkDueDate("2026-02-30", "2026-01-06")).toBe("invalid");
    expect(checkDueDate("13-12-2026", "2026-12-06")).toBe("invalid");
  });

  test("the screen suggests seven days from today in the business time zone", () => {
    // 23:30 in Jakarta on 6 December is still 6 December there.
    expect(defaultDueDate(new Date("2026-12-06T16:30:00Z"), "Asia/Jakarta")).toBe("2026-12-13");
    expect(defaultDueDate(new Date("2026-12-06T17:30:00Z"), "Asia/Jakarta")).toBe("2026-12-14");
    expect(addDays("2026-12-28", 7)).toBe("2027-01-04");
  });

  test("the limit counts open kasbon plus this one; no limit never needs approval", () => {
    expect(overLimit(rina, 60_000, 40_000)).toBe(false);
    expect(overLimit(rina, 60_000, 40_001)).toBe(true);
    expect(overLimit(anton, 10_000_000, 1)).toBe(false);
    expect(overLimit({ receivable_limit: 0 }, 0, 1)).toBe(true);
  });

  test("open kasbon: synced rows, kasbon of sales in the outbox, minus repayments in the outbox", () => {
    const rows = [kasbonRow("k-1", "2026-12-10", 50_000), kasbonRow("k-2", "2026-12-03", 20_000)];
    const pending = [
      mutation("order.complete", {
        order: {
          id: "o-new",
          number: "KMG-K1-261206-0003",
          customer_id: "c-1",
          closed_at: "2026-12-06T03:00:00Z",
        },
        payments: [
          { id: "pay-cash", method_code: "cash", amount: 5_000, tendered: 5_000, change_due: 0 },
          { id: "k-3", method_code: "receivable", amount: 30_000, due_date: "2026-12-13" },
        ],
      }),
      mutation("receivable.payment", { payments: [{ id: "r-1", receivable_id: "k-2", amount: 20_000 }] }, 2),
      mutation("receivable.payment", { payments: [{ id: "r-2", receivable_id: "k-1", amount: 10_000 }] }, 3),
    ];
    const open = openKasbon(rows, pending);
    expect(open.map((k) => [k.id, k.outstanding, k.pending])).toEqual([
      ["k-1", 40_000, false],
      ["k-3", 30_000, true],
    ]);
    expect(outstandingOf(open, "c-1")).toBe(70_000);
    expect(openKasbon([{ ...rows[0], archived_at: "x" }], [])).toEqual([]);
  });

  test("a repayment goes to the oldest due first, one payment per kasbon; cash change on the last part", () => {
    const open = openKasbon(
      [
        kasbonRow("k-1", "2026-12-10", 50_000),
        kasbonRow("k-2", "2026-12-03", 20_000),
        kasbonRow("k-3", "2026-12-01", 9_000, "c-2"),
      ],
      [],
    );
    let n = 0;
    const plan = planRepayment(
      open,
      {
        customerId: "c-1",
        amount: 30_000,
        method_code: "cash",
        method_name: "Tunai",
        kind: "cash",
        tendered: 50_000,
      },
      () => `p-${++n}`,
      "2026-12-06T03:00:00Z",
      "shift-1",
    );
    if ("error" in plan) throw new Error(plan.error);
    expect(plan.payload.shift_id).toBe("shift-1");
    expect(plan.payload.payments).toEqual([
      {
        id: "p-1",
        receivable_id: "k-2",
        method_code: "cash",
        amount: 20_000,
        tendered: 20_000,
        change_due: 0,
        created_at: "2026-12-06T03:00:00Z",
      },
      {
        id: "p-2",
        receivable_id: "k-1",
        method_code: "cash",
        amount: 10_000,
        tendered: 30_000,
        change_due: 20_000,
        created_at: "2026-12-06T03:00:00Z",
      },
    ]);
    // Every cash part is consistent the way the server checks it.
    for (const p of plan.payload.payments) expect((p.tendered ?? 0) - (p.change_due ?? 0)).toBe(p.amount);
    expect(plan.change).toBe(20_000);
    expect(plan.outstandingAfter).toBe(40_000);
    expect(plan.parts.map((p) => p.left)).toEqual([0, 40_000]);
  });

  test("a transfer repayment has no shift and keeps its reference", () => {
    const open = openKasbon([kasbonRow("k-1", "2026-12-10", 50_000)], []);
    const plan = planRepayment(
      open,
      {
        customerId: "c-1",
        amount: 50_000,
        method_code: "bca",
        method_name: "BCA",
        kind: "manual",
        tendered: 50_000,
        reference: " TRX1 ",
      },
      () => "p-1",
      "2026-12-06T03:00:00Z",
      "shift-1",
    );
    if ("error" in plan) throw new Error(plan.error);
    expect(plan.payload).toEqual({
      customer_id: "c-1",
      shift_id: null,
      payments: [
        {
          id: "p-1",
          receivable_id: "k-1",
          method_code: "bca",
          amount: 50_000,
          reference: "TRX1",
          created_at: "2026-12-06T03:00:00Z",
        },
      ],
    });
    expect(plan.outstandingAfter).toBe(0);
  });

  test("a repayment above what is open, short cash or for nobody's kasbon is refused", () => {
    const open: Kasbon[] = openKasbon([kasbonRow("k-1", "2026-12-10", 50_000)], []);
    const base = { customerId: "c-1", method_code: "cash", method_name: "Tunai", kind: "cash" as const };
    const plan = (amount: number, tendered: number, customerId = "c-1") =>
      planRepayment(open, { ...base, customerId, amount, tendered }, () => "p", "t", null);
    expect(plan(50_001, 60_000)).toEqual({ error: "over" });
    expect(plan(40_000, 30_000)).toEqual({ error: "short" });
    expect(plan(0, 0)).toEqual({ error: "invalid" });
    expect(plan(10_000, 10_000, "c-2")).toEqual({ error: "nothing_open" });
  });
});
