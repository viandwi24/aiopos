import { describe, expect, test } from "bun:test";
import { messages } from "#lib";
import type { Person } from "./api.js";
import { toPerson } from "./api.js";
import { staffProblemText } from "./errors.js";
import {
  buildCreate,
  buildUpdate,
  discountChange,
  discountText,
  emptyForm,
  formOf,
  hasErrors,
  needsNewPin,
  pinError,
  pinPairError,
  sortPeople,
  validate,
} from "./rules.js";

function person(over: Partial<Person> = {}): Person {
  return {
    id: "p1",
    display_name: "Dimas",
    role: "cashier",
    status: "active",
    has_pin: true,
    all_outlets: true,
    outlet_ids: [],
    discount_limit_bp: 0,
    ...over,
  };
}

describe("PIN length by role", () => {
  test("a cashier takes 4 to 6 digits, every other role exactly 6", () => {
    expect(pinError("cashier", "1234")).toBeUndefined();
    expect(pinError("cashier", "123456")).toBeUndefined();
    expect(pinError("cashier", "123")).toBeDefined();
    expect(pinError("cashier", "1234567")).toBeDefined();
    expect(pinError("manager", "123456")).toBeUndefined();
    expect(pinError("manager", "1234")).toBeDefined();
    expect(pinError("supervisor", "12345")).toBeDefined();
    expect(pinError("owner", "123456")).toBeUndefined();
  });

  test("only digits, and not empty", () => {
    expect(pinError("cashier", "")).toBe("PIN wajib diisi.");
    expect(pinError("cashier", "12a4")).toBe("PIN hanya angka.");
    expect(pinError("cashier", "12 4")).toBe("PIN hanya angka.");
  });

  test("the second entry must match", () => {
    expect(pinPairError("cashier", "1234", "1234")).toEqual({});
    expect(pinPairError("cashier", "1234", "1235")).toEqual({ again: "Kedua PIN harus sama." });
    expect(pinPairError("cashier", "12", "12").pin).toBeDefined();
  });
});

describe("when a change needs a new PIN", () => {
  test("a cashier made manager needs one; manager to supervisor or cashier does not", () => {
    expect(needsNewPin(person({ role: "cashier" }), "manager")).toBe(true);
    expect(needsNewPin(person({ role: "cashier" }), "cashier")).toBe(false);
    expect(needsNewPin(person({ role: "manager" }), "supervisor")).toBe(false);
    expect(needsNewPin(person({ role: "manager" }), "cashier")).toBe(false);
  });

  test("someone with no PIN needs one, except the owner", () => {
    expect(needsNewPin(person({ has_pin: false }), "cashier")).toBe(true);
    expect(needsNewPin(person({ role: "owner", has_pin: false }), "owner")).toBe(false);
  });

  test("a disabled person gets the PIN when activated, not when edited", () => {
    expect(needsNewPin(person({ status: "disabled", has_pin: false }), "manager")).toBe(false);
  });
});

describe("the form", () => {
  test("adding needs a name, a PIN that fits the role, and an outlet choice", () => {
    const form = { ...emptyForm(), name: "  ", pin: "12", pinAgain: "12", allOutlets: false };
    const errors = validate(form, true);
    expect(errors.name).toBe("Nama wajib diisi.");
    expect(errors.pin).toBeDefined();
    expect(errors.outlets).toBeDefined();
    expect(hasErrors(errors)).toBe(true);
    expect(hasErrors(validate({ ...emptyForm(), name: "Sari", pin: "1234", pinAgain: "1234" }, true))).toBe(
      false,
    );
  });

  test("two PINs that differ are an error on the second field", () => {
    const form = { ...emptyForm(), name: "Sari", pin: "1234", pinAgain: "1235" };
    expect(validate(form, true)).toEqual({ pinAgain: "Kedua PIN harus sama." });
  });

  test("a name longer than the server takes is refused here", () => {
    expect(validate({ ...emptyForm(), name: "a".repeat(81) }, false).name).toContain("80");
  });

  test("the PIN fields only count when they are shown", () => {
    expect(hasErrors(validate({ ...emptyForm(), name: "Sari" }, false))).toBe(false);
  });

  test("create sends the id, the trimmed name, the role and the PIN; outlets only when limited", () => {
    const base = { ...emptyForm(), name: " Sari ", pin: "1234", pinAgain: "1234" };
    expect(buildCreate("id-1", base)).toEqual({
      id: "id-1",
      display_name: "Sari",
      role: "cashier",
      pin: "1234",
      all_outlets: true,
    });
    expect(buildCreate("id-1", { ...base, allOutlets: false, outletIds: ["o1"] }).outlet_ids).toEqual(["o1"]);
  });

  test("create sends a discount limit only when one is typed (empty: the role's default)", () => {
    const base = { ...emptyForm(), name: "Sari", pin: "1234", pinAgain: "1234" };
    expect(buildCreate("id-1", base).discount_limit_bp).toBeUndefined();
    expect(buildCreate("id-1", { ...base, discountLimit: "12,5" }).discount_limit_bp).toBe(1250);
    expect(buildCreate("id-1", { ...base, discountLimit: "0" }).discount_limit_bp).toBe(0);
  });

  test("owner cannot be added", () => {
    expect(() => buildCreate("id-1", { ...emptyForm(), role: "owner" })).toThrow();
  });
});

describe("what a change sends", () => {
  test("nothing changed sends nothing", () => {
    const p = person();
    expect(buildUpdate(p, formOf(p), false)).toEqual({});
  });

  test("only the changed fields, never the PIN unless asked", () => {
    const p = person();
    expect(buildUpdate(p, { ...formOf(p), name: " Sari " }, false)).toEqual({ display_name: "Sari" });
    expect(
      buildUpdate(p, { ...formOf(p), role: "manager", pin: "123456", pinAgain: "123456" }, true),
    ).toEqual({
      role: "manager",
      pin: "123456",
    });
  });

  test("outlets: limiting sends the list, going back to all sends only the flag, same list sends nothing", () => {
    const all = person();
    expect(buildUpdate(all, { ...formOf(all), allOutlets: false, outletIds: ["o1", "o2"] }, false)).toEqual({
      all_outlets: false,
      outlet_ids: ["o1", "o2"],
    });
    const some = person({ all_outlets: false, outlet_ids: ["o1", "o2"] });
    expect(buildUpdate(some, { ...formOf(some), outletIds: ["o2", "o1"] }, false)).toEqual({});
    expect(buildUpdate(some, { ...formOf(some), allOutlets: true }, false)).toEqual({ all_outlets: true });
  });

  test("the owner's role is never sent", () => {
    const owner = person({ role: "owner" });
    expect(buildUpdate(owner, { ...formOf(owner), name: "Rani" }, false)).toEqual({ display_name: "Rani" });
  });
});

describe("the list", () => {
  test("owner first, then by role, then by name", () => {
    const sorted = sortPeople([
      person({ id: "1", display_name: "Wati", role: "cashier" }),
      person({ id: "2", display_name: "Budi", role: "manager" }),
      person({ id: "3", display_name: "Rani", role: "owner" }),
      person({ id: "4", display_name: "Andi", role: "cashier" }),
    ]);
    expect(sorted.map((p) => p.display_name)).toEqual(["Rani", "Budi", "Andi", "Wati"]);
  });

  test("an entry the contract left incomplete is skipped, missing flags read as false", () => {
    expect(toPerson({ id: "a", role: "cashier", status: "active" })).toBeNull();
    expect(toPerson({ id: "a", display_name: "Sari", role: "cashier", status: "active" })).toEqual({
      id: "a",
      display_name: "Sari",
      role: "cashier",
      status: "active",
      has_pin: false,
      all_outlets: false,
      outlet_ids: [],
      discount_limit_bp: null,
    });
  });
});

describe("discount limit", () => {
  test("shown as percent, sent as basis points without floats", () => {
    expect(discountText(2000)).toBe("20");
    expect(discountText(1250)).toBe("12,5");
    expect(discountText(null)).toBe("");
    expect(discountChange(0, "12,5")).toBe(1250);
    expect(discountChange(0, "0,29")).toBe(29);
  });

  test("unchanged or empty text sends nothing, so a role change keeps the new role's default", () => {
    expect(discountChange(2000, "20")).toBeUndefined();
    expect(discountChange(2000, "20,0")).toBeUndefined();
    expect(discountChange(2000, "")).toBeUndefined();
    const p = person({ role: "supervisor", discount_limit_bp: 2000 });
    expect(buildUpdate(p, { ...formOf(p), role: "cashier", pin: "", pinAgain: "" }, false)).toEqual({
      role: "cashier",
    });
    expect(buildUpdate(p, { ...formOf(p), discountLimit: "30" }, false)).toEqual({ discount_limit_bp: 3000 });
  });

  test("a bad limit is a field error; the owner's limit is never sent", () => {
    expect(
      validate({ ...emptyForm(), name: "Sari", discountLimit: "101" }, false).discountLimit,
    ).toBeDefined();
    expect(
      validate({ ...emptyForm(), name: "Sari", discountLimit: "1,234" }, false).discountLimit,
    ).toBeDefined();
    const owner = person({ role: "owner", discount_limit_bp: 10000 });
    expect(buildUpdate(owner, { ...formOf(owner), discountLimit: "50" }, false)).toEqual({});
  });

  test("cannot_grant reads as its own sentence", () => {
    expect(staffProblemText({ status: 403, code: "cannot_grant" })).toBe(messages.staff.errors.cannot_grant);
  });
});

describe("refusals", () => {
  test("each server code reads as its own sentence", () => {
    const codes = [
      "pin_taken",
      "pin_length",
      "pin_required",
      "last_owner",
      "cannot_disable_self",
      "cannot_grant",
      "outlet_invalid",
      "id_taken",
      "reauth_required",
    ];
    const texts = codes.map((code) => staffProblemText({ status: 422, code }));
    expect(new Set(texts).size).toBe(codes.length);
    expect(staffProblemText({ status: 409, code: "pin_taken" })).toContain("PIN ini sudah dipakai");
  });

  test("other refusals fall back to the status", () => {
    expect(staffProblemText({ status: 0, code: "network" })).toContain("Tidak tersambung");
    expect(staffProblemText({ status: 403, code: "forbidden" })).toContain("tidak boleh");
    expect(staffProblemText({ status: 422, code: "validation", detail: "Nama kosong" })).toContain(
      "Nama kosong",
    );
    expect(staffProblemText({ status: 500, code: "" })).toContain("kesalahan");
  });
});
