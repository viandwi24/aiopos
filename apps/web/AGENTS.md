# apps/web — Admin, owner and public pages

SvelteKit with server rendering. Built with `adapter-node` and run with Bun (`bun run build`, then
`bun run start`, which is `bun ./build/index.js`). `svelte-adapter-bun` is not used (decided in #10, approved
by Arka). Dev server: `bun run dev` on port 5174.

Route groups: `(admin)` web back office, `(owner)` phone summary (signed in, browser-rendered), `(public)` digital receipts and
sign-up. The cashier is NOT here; it is `apps/pos`.

## Rules

- Look, tokens and components: `DESIGN.md` (admin is the dense variant, owner phone is mobile-first).
  Components come from `@pos/ui` (`@pos/ui/ui/<name>` for edmi-ui ones); do not copy them into this app.
- All words go through `src/lib/messages/` (Indonesian); the product name only comes from `@pos/config`.
- Talk to the API only through the generated client in `@pos/contracts`. No hand-written request types.
- Money display through `formatIDR` from `@pos/ui`; never compute totals here, read them from the API.
- Public receipt pages use the random receipt token, never the order ID, and never show the
  customer phone number (`docs/specs/receipts.md`).
- No imports from `apps/pos`. Shared code goes to `packages/`.
- Permission checks happen on the server; hiding a button is not a permission check.
- `businessStore.outlets` is empty at `onMount` when a page is opened directly (refresh). Pick a
  default outlet in an `$effect` guarded by `businessStore.ready`, like `admin/stok`, not in `onMount`.

## Structure

- `src/env.ts`: environment (`PUBLIC_API_URL`, read at start, so one build runs against any API). Read it
  from `$app/env/public`; SvelteKit 3 has no `$env/*`.
- `src/lib/api/`: the one API client (`makeApiClient`, cookie session, CSRF header on changes) and the
  `session` (name, businesses, active business, CSRF token). The CSRF token is not a readable cookie
  across hosts: it comes from `GET /auth/session`. `result.ts` has the shared `Result`, `settle`,
  `settleEmpty` (204 answers have no body: success is `response.ok`).
- `src/lib/auth/`: sign-in calls and texts. `src/routes/(admin)/+layout.ts` asks for the session on
  every admin load (SPA, `ssr = false`); 401 goes to `/masuk?next=...` (`safeNext` only lets paths
  of this app through). `/masuk` lives in the `(auth)` group.
- `src/lib/sync-review/`: "Perlu ditinjau" (US-143, `/admin/sinkron`): refused and flagged sync data of every tablet
  (`GET /sync/reviews`, `POST /sync/reviews/{id}/resolve`). One sentence per code in `messages/sync-review.ts`; held
  data of a revoked tablet links to the devices screen instead of a resolve button.
- `src/lib/devices/`: the devices screen (A-12, `/admin/perangkat`): pairing code (shown once, countdown from
  `expires_at`), list with last seen and unsynced count, revoke. All calls use the typed client of the
  contract (`GET /outlets`, `/devices`, `/devices/pairing-codes`, `/devices/{id}/revoke`).
- `src/lib/catalog/`: the catalog screen (A-05). `api.ts` wraps each call and returns a `Result`;
  `product-form.ts`, `price.ts`, `summary.ts`, `errors.ts` hold the rules and are tested with `bun test`
  (no browser); `*.svelte` only draw. Ids of new things are made in the browser and double as the
  `Idempotency-Key`, so a retry never makes a second product.
- `src/lib/staff/`: the staff screen (A-11, CORE-05). The list is `GET /staff`; add and change are `POST /staff` and
  `PATCH /staff/{id}` (only the changed fields are sent). A PIN is typed twice, only goes out in a body and is never
  shown again; its length rule by role (cashier 4 to 6, others 6) lives in `rules.ts` next to the server's. Those two
  calls are sensitive: 403 `reauth_required` opens the password prompt (`lib/auth/reauth*.ts`, `POST /auth/reauth`)
  and the same call, with the same id, runs once more. The fake for browser tests is `e2e/fake-staff-api.ts`
  (it extends the catalog fake and keeps the server's PIN and owner rules).
- `src/lib/platform/`: the admin home (`/admin`, renders the `owner.home_cards` slot and knows no module by name), the
  module switches (`/admin/modul`) and the card of `insights.daily_tally` (#42). `ModulesStore` reads which modules
  the chosen business has and is the one caller of `registry.setActive`; the layout loads it per business, a failed
  read leaves every slot empty. `api.ts` calls `GET /modules`, `POST /modules/{key}/enable|disable` and
  `GET /insights/daily-tally` on the typed client (contract of #136) and still checks every answer with `toModule` /
  `toTally`, so a malformed reply is a 502 `malformed_reply`, not a crash. The fake is `e2e/fake-platform-api.ts`.
- `src/lib/shell/`: the admin frame. `nav.ts` is the one menu (groups, which role sees what, entries without a screen
  yet are drawn "Segera" without a link); `sidebar-content.svelte` is shared by the laptop sidebar and the phone
  drawer; `business-switcher.svelte` switches `session.businessId`; `BusinessStore` (`instance.ts`) reads
  `GET /businesses` (type, plan, preset, time zone) and `GET /outlets` (scope chip in the top bar) per business.
- `src/lib/ui/`: web-only shared pieces (page header, panel, empty state, confirm dialog, switch row, select). Move
  them to `packages/ui` when another app needs them.
- `src/lib/onboarding/`: sign-up, code, password reset and "Buat usaha" (`(auth)/daftar`, `/verifikasi`,
  `/lupa-password`, `/mulai`). The contact waiting for a code lives in sessionStorage (`pending.ts`), never in the
  URL. New business and outlet ids are UUIDv7 (`lib/ids.ts`) and double as the Idempotency-Key. An account
  without a business is sent to `/mulai` by the admin layout.
- `src/lib/settings/`: `/admin/pengaturan` (owner only): `PATCH /settings` sends only changed fields, rates typed
  as percent and converted to basis points on the text (no floats); `reauth_required` opens the password prompt
  and resends once. Preset (`PUT /settings/preset`) and outlets (`GET/POST /outlets`) are tabs of the same page.
- `src/lib/home/`: the "Hari ini" home: `GET /reports/sales-summary` for today and yesterday in the business zone,
  device health from `GET /devices`, and the "Mulai berjualan" steps; module cards stay in the slot below.
- `src/lib/modifiers/`: option groups (CORE-09, `/admin/produk/opsi`) and the "Opsi" dialog on a product row
  (`PUT /products/{id}/modifier-groups` with the product ETag). An edit sends new options first, then the group's
  bounds, then changed options, so `modifier_min_exceeds_options` only fires for a real mistake.
- `src/lib/imports/`: product import wizard (CORE-10, `/admin/produk/impor`): template as a blob, dry run with
  per-row errors, then the same file and choices committed under one Idempotency-Key.
- `src/lib/payment-methods/`: the "Metode pembayaran" tab of `/admin/pengaturan` (CORE-18): order with up/down
  (`PUT /payment-methods/order`), on/off, new manual method. `methodName` also names codes on orders and shifts.
- `src/lib/piti/`: "Pembayaran digital (QRIS)" (CORE-38, `/admin/pembayaran/digital`, `/piti-sendiri`, owner only): `rules.ts` (status of the card, stepper, document and form checks, route options; tested with `bun test`), `api.ts` on the typed client. NIK, account numbers and keys only travel in a request body; keys come back as last four characters. The fake is `e2e/fake-piti-api.ts`.
- `src/lib/orders/`: transactions (CORE-34, `/admin/transaksi` and `/admin/transaksi/[id]`). Filters live in the URL
  (`filterFromUrl`/`filterToUrl`, `replaceState` so the layout load does not run again); pages use
  `api/cursor-list.svelte.ts`. The detail page keeps a marked "Batal & refund" panel for the void/refund actions.
- `src/lib/customers/`: customers and kasbon (A-09, CORE-30/20, `/admin/pelanggan`, `/admin/pelanggan/kasbon`). Rules in
  `rules.ts` (form, phone normalised like the server, kasbon tabs, repayment <= outstanding) tested with `bun test`. A phone
  conflict is decided by setting a phone (keep the old one, or clear it on the holder and move it). Kasbon due today feeds
  the owner's "Perlu dilihat" from `receivables_due` of `/reports/owner-summary`.
- `src/lib/shifts/`: shifts and cash (CORE-25/27, `/admin/shift`). Expected cash, variance and breakdown are null
  without `shift.view_expected`: they are hidden, never worked out in the browser.
- `src/lib/data/`: log audit (CORE-35, `/admin/audit`, `GET /audit-log`, nama aksi dalam `messages/data.ts`) and
  "Data & akses" (`/admin/pengaturan/data`): full export (CORE-36, `POST /exports` is sensitive, the page polls
  `GET /exports/{id}` until ready and downloads the zip as a blob) and support access (US-152, grant is sensitive).
- `src/lib/receipts/`: the digital receipt page (P-01, `/(public)/struk/[token]`, browser-rendered so the API rate limit counts each shopper, `noindex`, headers in `src/hooks.server.ts`, `GET /public/receipts/{token}` without cookies) and the live receipt preview of the "Struk" settings tab. Both draw `ReceiptPreview` from `@pos/ui`; amounts come from the API or are a fixed sample.
- `src/lib/owner/`: the owner's phone summary (H-01, `/owner`, behind the same sign-in gate as the admin): today
  against yesterday and the "Perlu dilihat" alerts (`ownerAlerts`).
- `src/lib/api/problem.ts`: `problemSentence` turns a refusal into one sentence (a screen's own codes first);
  `src/lib/time.ts` shows moments in the business zone (`dateTimeIn`, `clockIn`).
- Words go in `src/lib/messages/<feature>.ts`, merged in `messages/id.ts`.
- Screens that call the API with the cookie set `ssr = false` in their `+page.ts`.
- `e2e/fake-catalog-api.ts` is an in-memory API for browser tests. It must keep the rules the screen
  relies on (If-Match, `sku_taken`, `last_active_variant`); change it together with the OpenAPI file.
- `page.route` fakes skip the browser's CORS checks. A flow that must hold on staging (web and API on
  other origins) is tested with `e2e/cors-server.ts`: the same fake behind a real server with the CORS
  rules of `apps/api/internal/platform/httpx/cors.go`. Keep its header list in step with that file.
- A sheet that reads the server's copy on open locks its fields until the read is back, and drops a read
  that arrives after the sheet was reopened: a late read replaces what was typed (#106).
- Bundle budget (decision 2026-12-11): the old test "all client assets within 0.7 MB" measured the whole build (~3 MB), which grows with every admin route and says nothing about what a person waits for. `e2e/web.spec.ts` "initial load budget" now measures decoded JS+CSS a first visit downloads until the screen is usable, per key route (like apps/pos): `/` 800 KB, `/masuk` 850 KB, `/admin` 1200 KB, `/admin/produk` 1250 KB (measured 661, 711, 1008, 1067 KB; about 15% headroom). Fonts are logged, not budgeted. Raise a limit only with a measured reason; new routes load lazily by route, so they must not move these numbers.

## Read before touching

- Screens: `docs/ux/screen-inventory.md` (A-xx admin, H-xx owner phone, P-xx public)
- Roles and permissions: `docs/architecture/auth-and-roles.md`
