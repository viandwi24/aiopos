---
name: review
description: Review a diff as an independent reviewer that did not write it. Use for PRs touching money, sync, RLS/tenancy, payments or migrations, or when asked to review.
---

# Independent review

You did not write this code. Judge only the diff, the specs and the docs; do not trust the
author's summary.

1. Read the PR's spec (`docs/specs/<module>.md`) and the Hard rules in `AGENTS.md`.
2. For each changed file, check:
   - tenancy: any query outside `tenant.Tx`? any `business_id` taken from input?
   - money: floats? math outside `sales/money` / `contracts/src/money`? new vector added?
   - append-only tables: any update/delete on orders, payments, refunds, cash or stock movements?
   - sync: idempotent on mutation ID? safe when late or duplicated?
   - migrations: expand-only? RLS + forced? composite FKs? index starts with `business_id`?
   - tests: does each acceptance criterion in the spec have a test named with its ID?
3. Report findings as: file:line, what is wrong, a concrete failing scenario. No style nits that
   Biome or gofmt would catch.
4. Say plainly if you found nothing serious. Do not invent issues.
