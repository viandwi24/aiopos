import { describe, expect, test } from "bun:test";
import type { Customer } from "./api.js";
import {
  buildCreate,
  buildPatch,
  canManage,
  canSetLimit,
  canWriteOff,
  customerFilterFromUrl,
  customerFilterToUrl,
  customerProblemText,
  customersQuery,
  daysBetween,
  dayText,
  defaultCustomerFilter,
  dueNote,
  formOf,
  hasErrors,
  normalizePhone,
  ordersHref,
  phoneHolder,
  phoneText,
  receivablesQuery,
  receivableTone,
  repayBody,
  repayMethods,
  tabFromUrl,
  tabToUrl,
  validate,
  validateRepay,
  writeOffReason,
} from "./rules.js";

const ID = "0193a1b2-0000-7000-8000-000000000001";

function customer(over: Partial<Customer> = {}): Customer {
  return {
    id: ID,
    name: "Bu Sari",
    phone: "081234567890",
    note: null,
    receivable_limit: 500000,
    phone_conflict: null,
    outstanding: 0,
    next_due_date: null,
    created_at: "2026-12-01T00:00:00Z",
    updated_at: "2026-12-01T00:00:00Z",
    archived_at: null,
    ...over,
  };
}

describe("permissions", () => {
  test("only the owner writes off; owner, manager and supervisor set a limit", () => {
    expect(canWriteOff({ role: "owner" })).toBe(true);
    expect(canWriteOff({ role: "manager" })).toBe(false);
    expect(canSetLimit({ role: "supervisor" })).toBe(true);
    expect(canSetLimit({ role: "cashier" })).toBe(false);
    expect(canSetLimit(null)).toBe(false);
    // The session's effective list wins: an owner who gave a manager write-off, took customer.manage from a cashier.
    expect(canWriteOff({ role: "manager", permissions: ["receivable.write_off"] })).toBe(true);
    expect(canManage({ role: "cashier", permissions: ["order.create"] })).toBe(false);
  });
});

describe("phone", () => {
  test("normalises like the server", () => {
    expect(normalizePhone("+62 812-3456-7890")).toBe("081234567890");
    expect(normalizePhone("0812 3456 7890")).toBe("081234567890");
    expect(normalizePhone("12345")).toBeNull();
    expect(normalizePhone("0812abc")).toBeNull();
    expect(normalizePhone("08+12345678")).toBeNull();
  });

  test("is shown in groups of four", () => {
    expect(phoneText("081234567890")).toBe("0812-3456-7890");
    expect(phoneText("+6281234567890")).toBe("0812-3456-7890");
    expect(phoneText(null)).toBe("");
  });
});

describe("customer form", () => {
  test("name is required, phone and limit are checked", () => {
    const errors = validate({ name: "  ", phone: "abc", note: "", limit: "1,5" });
    expect(Object.keys(errors).sort()).toEqual(["limit", "name", "phone"]);
    expect(hasErrors(validate({ name: "Budi", phone: "", note: "", limit: "500.000" }))).toBe(false);
  });

  test("a new customer sends only what is filled; the limit only when the role may set it", () => {
    const form = { name: "  Pak   Budi ", phone: "0812 1111 2222", note: "", limit: "250.000" };
    expect(buildCreate(ID, form, true)).toEqual({
      id: ID,
      name: "Pak Budi",
      phone: "0812 1111 2222",
      receivable_limit: 250000,
    });
    expect(buildCreate(ID, form, false)).toEqual({ id: ID, name: "Pak Budi", phone: "0812 1111 2222" });
  });

  test("a change sends only changed fields; emptied fields are null", () => {
    const c = customer({ note: "Langganan" });
    expect(buildPatch(c, formOf(c), true)).toEqual({});
    // The same number written differently is not a change.
    expect(buildPatch(c, { ...formOf(c), phone: "+62 812 3456 7890" }, true)).toEqual({});
    expect(buildPatch(c, { ...formOf(c), phone: "", note: "", limit: "" }, true)).toEqual({
      phone: null,
      note: null,
      receivable_limit: null,
    });
    expect(buildPatch(c, { ...formOf(c), limit: "" }, false)).toEqual({});
    // An older "+62" number kept as it is sends nothing.
    const old = customer({ phone: "+6281234567890" });
    expect(buildPatch(old, formOf(old), true)).toEqual({});
  });
});

describe("customer filters", () => {
  test("round-trip through the URL", () => {
    const f = { q: "sari", withDebt: true, conflicts: true, archived: false };
    const url = customerFilterToUrl(f);
    expect(url).toBe("?q=sari&utang=1&konflik=1");
    expect(customerFilterFromUrl(new URLSearchParams(url.slice(1)))).toEqual(f);
    expect(customerFilterToUrl(defaultCustomerFilter())).toBe("");
  });

  test("become the API query", () => {
    expect(customersQuery({ q: " 0812 ", withDebt: true, conflicts: false, archived: true })).toEqual({
      q: "0812",
      with_debt: true,
      include_archived: true,
    });
    expect(customersQuery(defaultCustomerFilter())).toEqual({});
  });

  test("the transactions link searches every day by name", () => {
    expect(ordersHref("0190a000-0000-7000-8000-00000000c001")).toBe(
      "/admin/transaksi?customer=0190a000-0000-7000-8000-00000000c001",
    );
  });
});

describe("kasbon list", () => {
  const today = "2026-12-09";

  test("each tab asks the server for its own list", () => {
    expect(receivablesQuery("open", today)).toEqual({ status: "open" });
    expect(receivablesQuery("overdue", today)).toEqual({ status: "open", overdue: true });
    expect(receivablesQuery("dueSoon", today)).toEqual({ status: "open", due_on_or_before: "2026-12-16" });
    expect(receivablesQuery("written_off", today)).toEqual({ status: "written_off" });
    expect(receivablesQuery("all", today)).toEqual({});
  });

  test("the tab lives in the URL; unknown falls back to open", () => {
    expect(tabFromUrl(new URLSearchParams("status=overdue"))).toBe("overdue");
    expect(tabFromUrl(new URLSearchParams("status=nope"))).toBe("open");
    expect(tabToUrl("open")).toBe("");
    expect(tabToUrl("paid")).toBe("?status=paid");
  });

  test("due notes and tones", () => {
    const open = { status: "open" as const, days_overdue: 0, due_date: "2026-12-12" };
    expect(dueNote(open, today)).toBe("3 hari lagi");
    expect(dueNote({ ...open, due_date: today }, today)).toBe("Jatuh tempo hari ini");
    expect(dueNote({ ...open, days_overdue: 4, due_date: "2026-12-05" }, today)).toBe("Terlambat 4 hari");
    expect(dueNote({ ...open, status: "paid" }, today)).toBeNull();
    expect(receivableTone({ status: "open", days_overdue: 2 })).toBe("destructive");
    expect(receivableTone({ status: "open", days_overdue: 0 })).toBe("info");
    expect(receivableTone({ status: "paid", days_overdue: 0 })).toBe("success");
    expect(daysBetween("2026-12-31", "2027-01-02")).toBe(2);
    expect(dayText("2026-12-09")).toBe("9 Des 2026");
  });
});

describe("repayment", () => {
  test("only cash and manual methods that are on", () => {
    const methods = [
      { code: "cash", kind: "cash", enabled: true },
      { code: "qris", kind: "qris", enabled: true },
      { code: "receivable", kind: "receivable", enabled: true },
      { code: "transfer", kind: "manual", enabled: true },
      { code: "card", kind: "manual", enabled: false },
    ];
    expect(repayMethods(methods).map((x) => x.code)).toEqual(["cash", "transfer"]);
  });

  test("amount must be positive and no more than what is owed", () => {
    const form = { method: "cash", amount: "50.000", reference: "" };
    expect(validateRepay(form, 50000)).toEqual({});
    expect(validateRepay({ ...form, amount: "50.001" }, 50000).amount).toBeDefined();
    expect(validateRepay({ ...form, amount: "0" }, 50000).amount).toBeDefined();
    expect(validateRepay({ ...form, amount: "1,5" }, 50000).amount).toBeDefined();
    expect(validateRepay({ ...form, method: "" }, 50000).method).toBeDefined();
    expect(validateRepay({ ...form, reference: "x".repeat(101) }, 50000).reference).toBeDefined();
  });

  test("the body carries the id, integer rupiah, and a reference only when given", () => {
    expect(repayBody(ID, { method: "transfer", amount: "20.000", reference: " TRX1 " })).toEqual({
      id: ID,
      method_code: "transfer",
      amount: 20000,
      reference: "TRX1",
    });
    expect(repayBody(ID, { method: "cash", amount: "1000", reference: "" })).toEqual({
      id: ID,
      method_code: "cash",
      amount: 1000,
    });
  });

  test("a write-off needs a reason of at most 200 characters", () => {
    expect(writeOffReason("  ")).toBeNull();
    expect(writeOffReason("x".repeat(201))).toBeNull();
    expect(writeOffReason(" pindah ")).toBe("pindah");
  });
});

describe("phone conflict and errors", () => {
  test("the holder is another customer with exactly that number", () => {
    const other = customer({ id: "other", phone: "081234567890" });
    const near = customer({ id: "near", phone: "0812345678901" });
    expect(phoneHolder("081234567890", ID, [customer(), near, other])?.id).toBe("other");
    expect(phoneHolder("081234567890", ID, [customer()])).toBeNull();
  });

  test("known refusals get their own sentence", () => {
    expect(customerProblemText({ status: 409, code: "customer_phone_taken" })).toContain("sudah dipakai");
    expect(customerProblemText({ status: 403, code: "receivable_limit_forbidden" })).toContain(
      "batas kasbon",
    );
    expect(customerProblemText({ status: 422, code: "repayment_exceeds_outstanding" })).toContain("melebihi");
  });
});
