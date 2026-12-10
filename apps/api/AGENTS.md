# apps/api — Go server

Modular monolith (`docs/decisions/0001-modular-monolith-go.md`). Module path `pos/api`.

## Layout

```
cmd/api/                 main: HTTP + SSE (worker joins here in MVP)
internal/platform/       no business logic: apperr, config, logx, httpx, db, dbtest, tenant, money,
                         auth (accounts, sessions, device tokens, roles, OTP, rate limits),
                         events (outbox publish, bus, dispatcher), jobs (in-process runner),
                         ext (orders.ext rules), modules (registry of compiled modules)
internal/core/<domain>/  one package per domain; public surface in <domain>/api
internal/core/<domain>/store/   sqlc output — generated, never edit
internal/modules/<name>/ phase 2 modules; same shape as a domain
internal/http/           thin handlers: decode → call domain api → encode
internal/http/gen/       oapi-codegen output + Unimplemented stubs — generated, never edit
queries/<domain>/*.sql   sqlc input (config: sqlc.yaml, schema = db/migrations)
scripts/                 gen.ts (bun run gen) and check.ts (bun run check)
```

Domains and their specs: tenancy, devices, staff (in tenancy), catalog, sales, payments, receipts,
cash, stock, customers, reports, sync, platform → `docs/specs/<domain>.md`.

## Rules (checked by `scripts/check-boundaries.ts`)

- `platform` imports no business code. `core/<a>` uses `core/<b>/api` only, never `<b>/store`.
- `modules` use `core/*/api`, never each other. `http` uses `*/api` and `platform/httpx` only.
- Every DB call for business data goes through `tenant.Tx(ctx, businessID, func(ctx, tx) error)`
  (`ReadTx` for reads, `GlobalTx` only for auth and webhooks before the business is known).
  `core`, `modules` and `http` may not import `pgxpool`, `database/sql` or `platform/db`; they receive
  a `*tenant.Runner`. Never nest `Tx` calls: pass the `tx` down.
- Core announces with `events.Publish(ctx, tx, ev)` inside the same `tx` as the change. Modules
  react only through `modules.Registry.Register` (manifest + subscriptions); a subscriber runs in
  its own transaction and is idempotent. Module switches go through `core/platform/api.Modules`.
  Never put pin, password, token or phone numbers in an event payload (rejected at publish).
- `context.Context` first; wrap errors with context: `fmt.Errorf("close shift %s: %w", id, err)`.
- Domain errors carry a `Code()` mapped to API problem codes (`docs/architecture/api-conventions.md` section 3).
- Time is UTC `time.Time` inside; convert to business time zone only in reports.
- `sales/money` is the only place order totals are computed. It uses plain `int64` because it
  mirrors the JSON vector contract; domain structs above it use `money.IDR`.

## Commands (from this folder)

```
bun run gen                      # oapi-codegen + Unimplemented stubs + sqlc; commit the result
bun run check                    # gofmt, gen (must change nothing), go vet, go test
go test ./...                    # unit + vectors, no database
go test -tags=integration ./...  # also migrations, RLS, idempotency store: needs DATABASE_URL
bun run test:race                # same tests under the race detector (see below)
```

`bun run check` runs the integration tests when `DATABASE_URL` is set (PostgreSQL 18, `docker
compose up -d db`, URL in `.env.example`) and warns loudly when it is not; in CI (`CI=true`) a
missing `DATABASE_URL` fails. Integration tests get a fresh migrated database each (`dbtest.New`).

Toolchain: Go 1.24+ and Bun. `oapi-codegen` is pinned as a `tool` in `go.mod` (`go tool oapi-codegen`);
`sqlc` is a separate binary (v1.30.0). `bun run tools:sqlc` installs the pinned release (sha256
checked) into `.tools/bin`, which `bun run gen` puts first on PATH; CI runs the same command. `gen`
is skipped for sqlc only if no `sqlc.yaml` exists.

### Race detector (`bun run test:race`)

`go test -race` needs cgo and a C compiler, and runs the integration tests, so it needs
`DATABASE_URL` too (the script fails when either is missing, it never skips quietly). The compiler
comes from the environment: `CC` if set, else `gcc` or `cc` on PATH. `RACE_COUNT=3` repeats every
test three times (default 1); extra arguments go to `go test`: `bun run test:race -- -run Shift`.

```
# gcc installed: nothing to set
DATABASE_URL=postgres://pos:pos@127.0.0.1:5432/pos bun run test:race

# no gcc: zig works as the C compiler. Go reads CC as ONE word, so "zig cc" does not work;
# use a wrapper script kept outside the repo (never commit it or the zig binary)
printf '#!/bin/sh\nexec /path/to/zig cc "$@"\n' > /path/to/zigcc && chmod +x /path/to/zigcc
CC=/path/to/zigcc RACE_COUNT=3 bun run test:race
```

Compiler binaries, wrappers and `.tools/` stay out of git. One passing run is not proof of no
races: use `RACE_COUNT` above 1 before a release.

## Runtime

- Config comes from environment variables only (`internal/platform/config`); every variable is in
  `.env.example`. Staging and production refuse to start with the example `SESSION_SECRET`.
- The server connects with `DATABASE_URL` (table owner), applies migrations when `MIGRATE_ON_START`
  (default: dev and staging yes, production no) and then runs every query as role `pos_app`
  (`SET ROLE` per connection). `pos_app` is not the owner and has no BYPASSRLS, so RLS applies.
- `GET /healthz` (alias `/health`): the process is alive, with `version` and `commit` from
  `internal/platform/buildinfo` (`-ldflags` in `apps/api/Dockerfile`); use it to confirm what is
  deployed. `GET /readyz`: 200 only when the database answers and no migration is pending, else a
  503 problem with `Retry-After`.
- Errors: return an `apperr.Error` (or wrap one). `httpx.WriteProblem` turns it into problem+json;
  anything else becomes `internal_error` without leaking text. Codes are a contract: never rename.
- POST with `Idempotency-Key` is replayed from storage for 24 h (Postgres in the server,
  `httpx.MemoryIdempotencyStore` in tests). Same key with a different request is 422
  `idempotency_key_reused`. 5xx, 401, 403 and 429 results are not stored, so they can be retried.
- Logs are JSON lines. The access log writes the route pattern, never the query string, headers or
  body. Mask phone numbers with `logx.MaskPhone`; never log tokens or OTPs.
- Access: every operation in `openapi.yaml` needs an entry in `internal/http/routepolicy.go` (public,
  account, member with permissions, device; `Sensitive` asks for a recent password). A test fails
  when the two drift, and an unlisted operation is refused at run time. Handlers read the caller from
  `auth.PrincipalFrom(ctx)`; the business id comes from there (membership or device), never from a body.
- One-time codes leave through `auth.OTPSender`. Only `MockSender` exists (`OTP_MODE=log|fixed`); no
  real SMS/WhatsApp/email provider is allowed in this phase. Never log a real user's code.
- Operations not built yet answer `501 not_implemented` through `gen.Unimplemented`. A domain
  implements `gen.ServerInterface` by embedding it and overriding its operations.

- Sync: `internal/core/sync` records each mutation in `sync_receipts` (`on conflict do nothing`, so a
  resend is `duplicate`), runs the domain handler (`Service.Register(type, handler)`) in a savepoint and
  serves `change_log` on pull. Domains plug in through `core/sync/api`; none registered yet except
  `device.heartbeat`. `internal/syncsim` is the deterministic simulation harness (two virtual devices,
  3G link, drops, duplicates); `SYNC_SIM_REAL=1` runs it in real time.
  Rejected and flagged receipts keep a whitelisted `summary` (`summary.go`); `review.go` serves "Perlu ditinjau"
  (US-143) through `core/devices` (scope, right) and writes `sync_review_resolutions` + audit in one transaction.

## Read before touching

- Tenancy and RLS: `docs/architecture/multitenancy.md`
- API shape: `docs/architecture/api-conventions.md`, contract `docs/architecture/openapi.yaml`
- Sync push/pull: `docs/architecture/offline-sync.md`
- Events and outbox: `docs/architecture/events.md`
