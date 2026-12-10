---
name: add-mutation
description: Add a new offline sync mutation type (cashier writes that go through the outbox). Use when the cashier must create or change data while offline.
---

# Add a sync mutation

A mutation must exist in four places or the device and server will disagree.

1. `docs/architecture/offline-sync.md` table "Jenis mutasi MVP": type `domain.verb`, payload, rule.
2. `docs/architecture/openapi.yaml` `Mutation.type` enum (the docs check compares both).
3. Server: handler in `apps/api/internal/core/sync` that dispatches to the domain. It must be
   idempotent on the mutation ID, accept late arrival (days), and flag instead of reject where the
   doc says so. Record in `sync_receipts`.
4. Client: `packages/sync` writer that applies the change locally and inserts into the outbox in
   one local transaction.
5. Tests: duplicate delivery, out-of-order delivery, staff deactivated while queued, and a case in
   the sync simulation harness (`docs/architecture/offline-sync.md` section 8).
6. Conflict rules: if two devices can touch the same record, add a row to section 5 of the doc.
