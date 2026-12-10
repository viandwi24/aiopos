---
name: add-endpoint
description: Add or change an HTTP endpoint of the Go API, contract first. Use for any new route, changed request/response shape, or new error code.
---

# Add an endpoint

1. **Contract first.** Edit `docs/architecture/openapi.yaml`. Follow `docs/architecture/api-conventions.md`:
   `/v1/...` plural nouns, problem+json errors with a stable `code`, `Idempotency-Key` on every POST
   that creates money or stock records, cursor pagination.
2. `bun run gen` → Go server interfaces (oapi-codegen) and TS types in `packages/contracts/gen`.
3. **Handler** in `apps/api/internal/http/<domain>.go`: decode → call `core/<domain>/api` → encode.
   No business logic and no SQL in handlers (boundary check enforces imports).
4. **Tenant.** `business_id` comes from the auth context only. Check the permission code from
   `docs/architecture/auth-and-roles.md` on the server.
5. **Tests:** handler test for status codes and error codes; contract test that the response
   matches the schema; isolation test that business B gets 404 for business A's IDs.
6. Additive changes only on `/v1`. Removing or renaming a field needs a deprecation window
   (`docs/architecture/api-conventions.md` section 7) because old cashier apps stay in the field.
