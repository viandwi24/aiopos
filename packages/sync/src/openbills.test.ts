import { expect, test } from "bun:test";
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { OPEN_BILL_REJECT_CODES, OPEN_BILL_REVIEW_CODES } from "./openbills";

// The Go handlers of the open-bill mutations and the code constants they use.
const sales = join(import.meta.dir, "../../../apps/api/internal/core/sales");
const handlers = ["openbill.go", "openbill_common.go", "split.go", "add_payment.go"];

/** Values of every `Reject*` / `Review*` constant in core/sales/api. */
function constants(): Map<string, string> {
  const out = new Map<string, string>();
  const dir = join(sales, "api");
  for (const f of readdirSync(dir).filter((f) => f.endsWith(".go") && !f.endsWith("_test.go"))) {
    for (const m of readFileSync(join(dir, f), "utf8").matchAll(
      /\b((?:Reject|Review)\w+)\s*=\s*"([a-z_]+)"/g,
    )) {
      out.set(m[1], m[2]);
    }
  }
  return out;
}

function used(prefix: "Reject" | "Review"): string[] {
  const names = new Set<string>();
  for (const f of handlers) {
    for (const m of readFileSync(join(sales, f), "utf8").matchAll(new RegExp(`api\\.(${prefix}\\w+)`, "g"))) {
      names.add(m[1]);
    }
  }
  const values = constants();
  return [...names].map((n) => {
    const v = values.get(n);
    if (!v) throw new Error(`no value for api.${n}`);
    return v;
  });
}

test("every rejection code of the open-bill handlers is known to the device", () => {
  const known = new Set<string>(OPEN_BILL_REJECT_CODES);
  expect(used("Reject").filter((c) => !known.has(c))).toEqual([]);
  // invalid(...) in the handlers answers invalid_payload.
  expect(known.has("invalid_payload")).toBe(true);
});

test("open-bill review codes are codes the handlers use", () => {
  const all = new Set(constants().values());
  expect(OPEN_BILL_REVIEW_CODES.filter((c) => !all.has(c))).toEqual([]);
});
