# AGENTS.md

Multitenant POS for Indonesian small businesses. A user registers, creates a business, and every
feature lives inside that business. Cashier is offline-first. Go API + SvelteKit + PostgreSQL 18.
Docs and UI text are Indonesian; code, names, comments and commits are English.

This file is the map. Detail lives in `docs/`; read only what your task touches.

## Map

| Path | What | Read first |
|---|---|---|
| `apps/api` | Go modular monolith: HTTP API, SSE, workers | `apps/api/AGENTS.md` |
| `apps/pos` | Cashier: static SvelteKit, offline, Capacitor Android in `android/` | `apps/pos/AGENTS.md` |
| `apps/web` | Admin, owner phone view, public receipts: SvelteKit on Bun | `apps/web/AGENTS.md` |
| `packages/contracts` | Generated API types, TS money calc, shared test vectors | `packages/contracts/AGENTS.md` |
| `packages/sync` | Local store, mutation outbox, push/pull | `packages/sync/AGENTS.md` |
| `packages/ui` | Design tokens, Svelte components, ESC/POS | `packages/ui/AGENTS.md` |
| `db` | Migrations (append-only) and seed data | `db/AGENTS.md` |
| `docs` | Product, specs, architecture, decisions, plans | `docs/README.md` |

Feature behaviour: `docs/specs/<module>.md` (one per backend domain). Look and components: `DESIGN.md`
(read it before any UI work). Why things are the way they
are: `docs/decisions/` (ADRs). Big picture in one page: `docs/ARCHITECTURE.md`.

## Commands

Bun is the only package manager and JS runtime. Never use npm, npx, pnpm, yarn or node.

```
bun run setup        # once: install deps, enable git hooks
bun run dev          # Postgres in Docker + all apps with reload
bun run gen          # regenerate sqlc + OpenAPI clients after changing SQL or openapi.yaml
bun run check        # everything CI runs: repo rules, Go vet/test, tsc, bun test
bun run check:changed  # same, only packages affected by your change (faster)
bunx biome check --write .   # format + lint TS/JS/JSON/Svelte
```

Go commands run inside `apps/api` (`go test ./...`), or via `bun run check` from the root.

## How to work

1. Find the feature ID (`CORE-xx`) and read its spec in `docs/specs/`. If behaviour is unclear,
   check `docs/delivery/open-questions.md`; if still unclear, stop and ask. Do not invent rules.
2. For work bigger than one PR, write a plan in `docs/plans/active/<id>-<slug>.md` first
   (template: `docs/plans/README.md`). Move it to `docs/plans/done/` when merged.
3. Build in vertical slices: migration → query → domain → handler → OpenAPI → client → UI → test.
4. Change behaviour → change the spec in the same PR. Change architecture → new ADR.
5. Finish with `bun run check` green and paste evidence (output, screenshot) in the PR.
6. Money, sync, RLS, payments: ask for review by a separate agent that did not write the code.

Skills for repeated jobs live in `.claude/skills/` (add-feature, add-endpoint, db-migration,
add-mutation, money-change, release, review). Use them; they encode the steps people forget.

## Hard rules (each one has cost someone money or data)

1. Every business query runs inside `tenant.Tx`. `business_id` comes from the session or device
   token, never from a request body or URL.
2. Money is integer rupiah (`int64` in Go, safe-integer `number` in TS). No floats, ever.
   Order math lives only in `sales/money` (Go) and `packages/contracts/src/money` (TS), and both
   must pass `packages/contracts/test-vectors/money`. A money change adds a vector.
3. Orders, payments, refunds, cash movements and stock movements are never deleted or updated in
   place. Corrections are new rows (`docs/decisions/0007-no-delete-transactions.md`).
4. IDs are UUIDv7 created by the client. The server accepts them; it does not reassign them.
5. Cashier UI never calls `fetch`. Writes go to the outbox in `packages/sync`.
6. Never hand-edit generated code (`gen/`, `store/`, `*.gen.ts`), `bun.lock`, `go.sum`, merged
   migrations or existing money vectors. Change the source and regenerate.
7. Migrations only expand. Dropping or renaming waits for the next release.
8. Tax rates, payment fees, legal text and provider API details are never written from memory.
   Use the sourced values in docs or ask.
9. No secrets in code, logs, fixtures or commits. `.env` is never read or committed.

## Gotchas

Add one line each time an agent or person gets something wrong. When a line repeats, turn it
into a test, lint or hook, then delete the line here.

- Postgres `set_config('app.business_id', ..., true)` is transaction-local; outside a transaction
  it silently does nothing and RLS returns zero rows, not an error.
- The API connects as `pos_app`, not the table owner. Tests that pass as superuser prove nothing
  about RLS.
- Order discount allocation ties go to the earlier line. Go `sort.SliceStable` and the TS
  comparator `i - j` both depend on that.
- A payment belongs to the shift open when it was paid, not when the order was created.
- PostgreSQL 18 Docker image stores data under `/var/lib/postgresql`; mount that, not `/data`.
- iPad Safari cannot print over Bluetooth or USB. Printing features need the Android wrapper.

## Stop and ask a human when

- The spec and the code disagree and you cannot tell which is right.
- A change would touch more than one domain's internals, or add a dependency.
- You need a production value, a real credential, or to run anything against production.
- A check fails twice for a reason you do not understand.
