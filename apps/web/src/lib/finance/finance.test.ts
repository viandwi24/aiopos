import { describe, expect, test } from "bun:test";
import { messages } from "#lib";
import { financeProblemText, signedAmount } from "./api.js";

describe("finance book", () => {
  test("a reversal counts as minus, a plain entry as plus", () => {
    expect(signedAmount({ amount: 5000, voids_entry_id: null })).toBe(5000);
    expect(signedAmount({ amount: 5000, voids_entry_id: "0192f5c0-0000-7000-8000-000000000001" })).toBe(
      -5000,
    );
  });

  test("a refusal names its field in Indonesian", () => {
    const e = messages.finance.errors;
    const refused = (code: string) => ({
      status: 422,
      code: "validation_failed",
      fields: [{ field: "x", code, message: "m" }],
    });
    expect(financeProblemText(refused("future_date"))).toBe(e.future_date);
    expect(financeProblemText(refused("invalid_amount"))).toBe(e.invalid_amount);
    expect(financeProblemText({ status: 409, code: "conflict" })).toBe(e.conflict);
    expect(financeProblemText({ status: 403, code: "forbidden" })).toBe(e.forbidden);
  });
});
