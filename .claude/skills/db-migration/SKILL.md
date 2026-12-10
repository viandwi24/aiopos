---
name: db-migration
description: Write a PostgreSQL migration for this repo safely (RLS, composite keys, expand-contract). Use whenever a task adds or changes a table, column, index, constraint or policy.
---

# Database migration

1. New file `db/migrations/NNNN_<slug>.sql`, next number. Never edit a merged migration.
2. **Business table checklist** (all required):
   - `business_id uuid not null references businesses(id)`
   - `id uuid not null` (client UUIDv7), `primary key (business_id, id)` or `unique (business_id, id)`
   - foreign keys to other business tables are composite: `(business_id, x_id) references x(business_id, id)`
   - `alter table t enable row level security; alter table t force row level security;`
   - policy `using (business_id = current_setting('app.business_id')::uuid)` with the same `with check`
   - grants to `pos_app` only for the operations the domain needs (transactions: no update/delete)
   - every index starts with `business_id`
3. **Expand-contract.** This release: add nullable column / new table, backfill, write both. A later
   release: switch reads, then drop. Never drop or rename in the same release as the code change.
4. Large tables: `create index concurrently` in its own migration without a transaction.
5. Add the table to the isolation test list (`docs/architecture/multitenancy.md` section 7) and
   update `docs/architecture/data-model.md` if the model changed.
6. Run against the compose database as `pos_app`, not as the owner, and run the isolation tests.
