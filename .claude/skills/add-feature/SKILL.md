---
name: add-feature
description: Build or change a cashier/admin feature identified by a CORE-xx or US-xxx ID, end to end as one vertical slice. Use whenever a task names a feature ID or asks for new user-facing behaviour.
---

# Add a feature

1. **Locate.** Find the ID in `docs/product/feature-catalog.md` → open its spec in `docs/specs/`.
   Read the module's Invariants and Gotchas first. Find the screen IDs in `docs/ux/screen-inventory.md`.
2. **Check open questions.** Search `docs/delivery/open-questions.md` for the topic. If the answer
   decides behaviour and is still open, stop and ask; do not guess.
3. **Plan** (skip for a one-PR change). Copy `docs/plans/README.md` template to
   `docs/plans/active/<ID>-<slug>.md`. List the slice steps below with files you expect to touch.
4. **Branch:** `feat/<ID>-<slug>`.
5. **Slice, in this order, each with its test:**
   - migration (`db-migration` skill) → `apps/api/queries/<domain>/*.sql` → `bun run gen`
   - domain logic in `apps/api/internal/core/<domain>`; public surface in `<domain>/api`
   - endpoint (`add-endpoint` skill) or sync mutation (`add-mutation` skill)
   - client: `bun run gen` → `packages/sync` / `apps/pos` / `apps/web`
   - UI text in Indonesian from message files; check `docs/ux/ux-principles.md`
6. **Acceptance criteria → tests.** Every criterion in the spec gets a test whose name contains the
   ID, e.g. `TestCORE24_RefundMixedPayment`, `test("CORE-24 refund mixed payment")`.
7. **Spec.** If behaviour differs from the spec in any way, update the spec in this PR.
8. **Done.** `bun run check` green. PR uses the template; paste the evidence. Move the plan to
   `docs/plans/done/`.
