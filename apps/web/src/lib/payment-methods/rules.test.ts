import { describe, expect, test } from "bun:test";
import {
  applyOrder,
  isLastEnabled,
  methodName,
  moveCode,
  nameProblem,
  ordered,
  type PaymentMethod,
  paymentMethodProblemText,
} from "./rules.js";

function method(code: string, sort: number, over: Partial<PaymentMethod> = {}): PaymentMethod {
  return { id: `id-${code}`, code, name: code.toUpperCase(), kind: "manual", enabled: true, sort, ...over };
}

const list = [
  method("qris", 1, { kind: "qris", name: "QRIS" }),
  method("cash", 0, { kind: "cash", name: "Tunai" }),
  method("card", 2, { name: "Kartu (EDC)" }),
];

describe("payment method order", () => {
  test("ordered by sort", () => {
    expect(ordered(list).map((x) => x.code)).toEqual(["cash", "qris", "card"]);
  });

  test("moving up and down sends every code exactly once", () => {
    expect(moveCode(list, "card", -1)).toEqual(["cash", "card", "qris"]);
    expect(moveCode(list, "cash", 1)).toEqual(["qris", "cash", "card"]);
    expect(moveCode(list, "cash", -1)).toEqual(["cash", "qris", "card"]);
    expect(moveCode(list, "nope", 1)).toEqual(["cash", "qris", "card"]);
  });

  test("an order can be shown before the server answers", () => {
    const next = applyOrder(list, ["card", "cash", "qris"]);
    expect(next.map((x) => [x.code, x.sort])).toEqual([
      ["card", 0],
      ["cash", 1],
      ["qris", 2],
    ]);
  });
});

describe("rules", () => {
  test("the last enabled method cannot be switched off", () => {
    const one = [method("cash", 0), method("qris", 1, { enabled: false })];
    expect(isLastEnabled(one, "cash")).toBe(true);
    expect(isLastEnabled(list, "cash")).toBe(false);
    expect(paymentMethodProblemText({ status: 409, code: "payment_method_last_enabled" })).toContain(
      "Minimal satu",
    );
  });

  test("a new name: required, at most 40, not a duplicate in another case", () => {
    expect(nameProblem("  ", list)).not.toBeNull();
    expect(nameProblem("x".repeat(41), list)).toContain("40");
    expect(nameProblem("kartu (edc)", list)).not.toBeNull();
    expect(nameProblem("Transfer BCA", list)).toBeNull();
  });

  test("names for codes seen on orders", () => {
    expect(methodName("card", list)).toBe("Kartu (EDC)");
    expect(methodName("cash", [])).toBe("Tunai");
    expect(methodName("ovo", [])).toBe("ovo");
  });
});
