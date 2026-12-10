---
name: money-change
description: Change how order totals, discounts, tax, service charge, rounding or refunds are calculated. Use for anything that alters a rupiah amount.
---

# Change money calculation

Money is calculated twice, in Go and TypeScript, and both must agree to the rupiah.

1. Read `docs/architecture/data-model.md` section 4 and `docs/decisions/0006-money-integer-rupiah.md`.
2. **Write the vector first.** Add `packages/contracts/test-vectors/money/v<N>.json` with input and
   expected output computed by hand and checked by a second person. Existing vectors are never
   edited unless an ADR changes the rule (hook-blocked).
3. Change `apps/api/internal/core/sales/money/money.go` and
   `packages/contracts/src/money/money.ts` in the same PR, the same way.
4. `cd apps/api && go test ./internal/core/sales/money` and `cd packages/contracts && bun test`.
5. Integer only. Rounding is round-half-up `(a*b + c/2) / c`. Allocation remainders go to the
   largest remainder, ties to the earlier line.
6. Update section 4 of the data model doc and the vector README table.
7. Ask for review by a separate agent with only the diff and the doc, not your reasoning.
