# packages/contracts

Shared truth between server and clients. Depends on nothing else in the repo (checked).

- `src/money/` — order money calculation in TypeScript. Twin of
  `apps/api/internal/core/sales/money`. Both must produce exactly `test-vectors/money/*.json`.
- `test-vectors/money/` — the contract. Never edit an existing vector without an ADR; add a new
  one for every rule change and every money bug (`test-vectors/money/README.md`).
- `src/receipt-link.ts` — digital receipt token (`newReceiptToken`, same shape rule as the Go
  `receipts/api.ParseToken`), receipt URL and the `wa.me` share link and text (CORE-22).
- `gen/` — TypeScript types generated from `docs/architecture/openapi.yaml` with
  openapi-typescript (`docs/decisions/0017-openapi-codegen.md`). Never edit; run `bun run gen`.

Check: `bun run check` here runs `tsc` and `bun test`. Changing money? Use the `money-change` skill.
