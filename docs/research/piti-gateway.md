# Piti by Layerbeat — gateway reference (from public docs)

Source of this file: https://docs.piti.id/id/ (Indonesian), read in full via https://docs.piti.id/llms-full.txt
(contains all 81 /id/ pages and 81 /en/ pages listed in https://docs.piti.id/sitemap.xml) and the OpenAPI file
https://pay.piti.id/openapi.yaml (OpenAPI 3.0.3, "Layerbeat Pay API" v0.1.0). Read date: 2026-12-11.
No sign-up/login was done. Values are quoted verbatim from the docs; anything not stated is marked "tidak disebut di docs".
The docs call the product both "Piti by Layerbeat" and "Layerbeat Pay" (signature header is `LayerbeatPay-Signature`).

---
## 1. What Piti is, business model, merchant/sub-merchant model

- "Piti by Layerbeat adalah payment gateway untuk bisnis di Indonesia. Dengan satu API, Anda membuat pembayaran, mengarahkan customer ke halaman pembayaran yang kami sediakan, lalu menerima webhook bertanda tangan saat pembayaran lunas. Uangnya kami cairkan ke rekening bank Anda." (https://docs.piti.id/id/)
- Aggregator vs licensed PJP: tidak disebut di docs. No mention of PJP, Bank Indonesia licence, OJK, or merchant-of-record wording. Docs only say card data goes to "halaman kartu yang aman milik mitra pembayaran kami" and QRIS merchants are "didaftarkan ke mitra pembayaran kami" (https://docs.piti.id/id/payments/credit-card/ , https://docs.piti.id/id/multi-merchant/). The upstream provider/acquirer is not named. `simulation_unavailable` error mentions "sandbox penyedia" (provider sandbox). So Piti evidently rides on one or more partner providers, but identity and licence status are tidak disebut di docs.
- Merchant of record: tidak disebut di docs. Money is "dicairkan ke rekening bank Anda" (merchant's own bank account) by settlement (https://docs.piti.id/id/finance/).
- Every business needs its own account + business verification (KYC) to go live. Test mode works immediately after sign-up; live keys only after "verifikasi bisnis" approved (https://docs.piti.id/id/authentication/ , /id/quickstart/).
- **Platform / sub-merchant: YES, via the "Multi-Merchant" add-on** (https://docs.piti.id/id/multi-merchant/, /id/addons/):
  - Add-on enabled after the parent business is **live**; owner/admin only; 2FA code required; parent accepts "Ketentuan Bisnis Induk" once (parent guarantees each partner's consent, acts for the partner under the power in its agreement, and "ikut bertanggung jawab atas refund dan chargeback dari pembayaran yang Anda buat untuk mitra").
  - Each sub-merchant is "bisnis tersendiri di Piti" with own bank account, own balance and settlement, own payments. Max 100 sub-merchants per business; an individual business max 3 cabang.
  - Two kinds (`kind`): `cabang` (branch on the parent's legal entity; uses parent's verification and parent's QRIS NMID; account in the parent's verified legal name) and `mandiri` / "mitra" (own legal entity, full own verification, own NMID "setelah didaftarkan ke mitra pembayaran kami", own PKS agreement signed by the partner with Piti by Layerbeat via emailed one-time link valid 30 days, no account needed).
  - One platform API key acts for any sub-merchant with header `Piti-Merchant: mch_...` (unknown id -> `404 not_found`). Sub-merchants have no own app/API key/webhook; their events go to the parent app's webhook with `business_id` = sub-merchant. Optional per-sub-merchant restricted "API Key" (payments only; refunds, split, parent_fee, balance, settlement, webhook, events, MCP -> `403 key_not_allowed`; live key needs 2FA).
  - Settlement per sub-merchant: parent sets schedule (Harian, Mingguan, Manual). Balance transfer parent<->cabang only (not mitra).
  - **Bagi hasil (platform fee)**: percent (up to 50%), fixed rupiah, or both, e.g. "dengan 2% + Rp500, Anda menerima Rp2.500 dari setiap pembayaran Rp100.000". Per payment override with `parent_fee` (whole rupiah <= amount) with `Piti-Merchant`; `409 parent_fee_off` if disabled. Refund returns the same share; parent's unsettled balance must cover or `insufficient_balance`.
  - **Split payment**: `splits: [{merchant_id, amount}]` on a payment made with the parent's own key (no `Piti-Merchant`, else `split_not_allowed`); max 10 parts, each merchant once, min Rp1 per part, total <= what the payment nets after Piti fee (`invalid_split`); in live every named merchant must be live; refund takes back proportional share from each.
  - Onboard via API (parent key without `Piti-Merchant`): `POST /v1/merchants`, `PATCH /v1/merchants/{id}/verification`, `POST /v1/merchants/{id}/verification/documents`, `PUT /v1/merchants/{id}/payout-account`, `POST /v1/merchants/{id}/verification/submit`, `GET /v1/merchants/{id}`, `POST /v1/merchants/{id}/agreement/sign-link`. "Tim kami memeriksanya seperti bisnis lain" (manual review).
  - Monthly report page (CSV) for parent and cabang; mitra has own report.
- Also: "Agent signup" (`POST /v1/accounts`) creates an *unclaimed test business* for AI agents; a human claims it (https://docs.piti.id/id/api/accounts/createAccount/). Not a live-sub-merchant mechanism (test only; expires in 30 days if unclaimed).
- Source: https://docs.piti.id/id/multi-merchant/ , /id/addons/ , /id/api/merchants/*

## 2. Payment methods and limits
(https://docs.piti.id/id/ , /id/payments/*)

| Method | `method` | Amount (IDR) | Payment open |
|---|---|---|---|
| QRIS (any bank/e-wallet app) | `qris` (default) | 1.000 – 10.000.000 ("batas QRIS dari Bank Indonesia") | up to 24 h (`expires_in` 60–86400, default 86400) |
| Virtual account: Mandiri, BRI, BNI, BSI, CIMB Niaga, Permata, Maybank, Danamon | `va` + `va_bank` = `mandiri`,`bri`,`bni`,`bsi`,`cimb`,`permata`,`maybank`,`danamon` | 10.000 – 100.000.000 (on `total`) | up to 24 h |
| Credit card: Visa, Mastercard, JCB, American Express (secure partner page) | `card` | 10.000 – 50.000.000 (total incl. fee) | up to 24 h |
| Customer chooses | `any` | 1.000 – 100.000.000 (each method keeps own range) | `expires_in` 60 – 2592000 s (30 days), default 86400 |

- Methods are toggled per app in dashboard ("Metode bayar"); `GET /v1/methods?amount=` shows availability (`available`, `unavailable_reason`: `coming_soon` | `disabled`).
- Card in live must be among methods applied for during business verification (`422 method_unavailable`). VA also can be `coming_soon` for a business.
- E-wallet-specific direct integration (GoPay/OVO/DANA etc.), retail outlets (Alfamart/Indomaret), paylink: tidak disebut di docs (e-wallets only via scanning QRIS). Dashboard "Tagihan" = `method: any` payment link sent by WhatsApp (Piti does not send the message itself). Direct-debit/auto-debit: none ("Tidak ada auto-debit dan tidak ada kartu tersimpan").
- QRIS: dynamic QR string in `qris.content`; QR has own short expiry `qris.expires_at` ("biasanya beberapa menit"); renew with `POST /v1/payments/{id}/qris` (returns unchanged if current QR has >30 s left; max 60 QR per payment; no new QR in the last minute before `expires_at`). Static QRIS: tidak disebut di docs. Fee for QRIS always on merchant (BI forbids charging customer).
- Hosted checkout page `https://pay.piti.id/pay/pay_...` (`checkout_url`), `embed.js` popup (`LayerbeatPay.open(url,{onPaid,onExpired,onClose})`, or `data-layerbeat-checkout`), `return_url` (https; http allowed in test; <=2048 chars; auto-redirect ~3 s after paid). Branding: name 1–60 chars, logo PNG/JPEG/WEBP <=48 KB, colour #rrggbb, themes Klasik/Modern/Lembut/Minimal. Checkout page cannot be iframed.
- Source: https://docs.piti.id/id/payments/qris/ , /virtual-account/ , /credit-card/ , /customer-choice/ , /payment-page/

## 3. Fees / MDR and settlement
- Fee schedule table for QRIS and VA: **tidak disebut di docs** (docs say "Angka fee di atas hanya contoh. Lihat biaya ... dengan GET /v1/methods?amount="). Fees are only discoverable per amount via `GET /v1/methods` (fields `fee`, `total`, `net`, `fee_payer`) or `fee` on the payment (locked at creation). Example values seen (illustrative, not a price list): QRIS amount 150000 -> fee 1050 (net 148950); VA amount 250000 -> fee 4000 (net 246000). (https://docs.piti.id/id/payments/qris/ , /virtual-account/)
- **Card (stated explicitly):** "2,8% dari jumlah + Rp2.500 per pembayaran yang berhasil. Biaya dihitung dan dikunci saat pembayaran dibuat." Examples: 100.000 merchant-pays fee 5.300 net 94.700; customer-pays fee 5.453 total 105.453. (https://docs.piti.id/id/payments/credit-card/)
- Who bears fee: QRIS always merchant. VA and card: per app (and per bank for VA) `fee_payer` = `merchant` (default) | `customer` (total = amount + fee). Refund returns `amount`, not the customer-paid fee; Piti's fee is not refunded. (https://docs.piti.id/id/payments/virtual-account/ , /refunds/)
- `any` payments: fee/total/net/fee_payer are final only after the buyer picks (set from app settings at pick time); before that fee 0.
- Settlement: "Kami mentransfernya ke rekening bank bisnis Anda dalam settlement, H+1 hari kerja." Each working day one settlement per business+mode of items booked before that day (Sat/Sun/national holidays not working days). Alternatives in dashboard: **Mingguan** (every Monday, one payout fee per week) or **Manual** (merchant triggers; remainder sent on last working day of month). `amount = payments + fees + refunds - payout_fee` (+ transfers, parent_fees, splits for Multi-Merchant). Delayed if: no verified payout account (live), refund in progress, amount <= 0. Payments under review are excluded. Status `pending|paid|failed` (failed -> re-included next working day). Email to owner/admin after each live transfer. No settlement webhook ("Belum ada webhook untuk settlement"). Payout fee (`payout_fee`) exists but its amount: tidak disebut di docs. (https://docs.piti.id/id/finance/)
- Withdrawal/disbursement API to arbitrary beneficiaries: tidak ada / tidak disebut di docs (payout only to the verified payout account; manual settlement cash-out in dashboard). Payout account must match KTP name (individual) or company name (PT/CV); passbook/statement/m-banking screenshot required; cannot change while under review; changes after approval need re-verification (settlements wait).
- Test mode: simulated settlements, `simulated: true`.
- Settlement/balance endpoints: `GET /v1/balance`, `/v1/revenue`, `/v1/metrics`, `/v1/settlements`, `/v1/settlements/{id}`, `/v1/settlements/{id}/payments`.
- Marketing-page pricing (piti.id): not read; tidak disebut di docs.

## 4. Auth, environments, signing, idempotency
(https://docs.piti.id/id/authentication/ , /id/idempotency/ , https://pay.piti.id/openapi.yaml)
- Base URL (single, both modes): `https://pay.piti.id` (API prefix `/v1`). Mode is decided by the key: `lbp_test_...` (test, no real money) vs `lbp_live_...` (live). No separate sandbox host.
- Auth: `Authorization: Bearer lbp_test_xxxxxxxx`. Server-side only; no CORS ("jangan pernah menaruh kunci di halaman web atau aplikasi mobile").
- Keys belong to an "app" (one integration); key sees only its app's payments/events/webhook (others -> `404 not_found`). Up to 10 active keys per app per mode; shown once, only hash stored; rotation = create new then revoke old. Read-only keys (only GET; else `403 read_only_key`). Keys created by a developer-role member cannot refund (`403 refund_not_allowed`). Roles: owner/admin/developer manage keys; viewer cannot.
- Live keys: only after business verification approved and account email confirmed; else `403 live_not_enabled`.
- Request signing: none (Bearer key only). Webhooks are signed (see 6).
- Idempotency: header `Idempotency-Key` (string <= 255 chars) **required** on `POST /v1/payments`, `POST /v1/payments/{id}/refunds`, `POST /v1/billing/plans`, `POST /v1/billing/subscriptions` (and merchant creation); else `400 idempotency_key_required`. Same key+body -> first response replayed with header `Idempotent-Replayed: true`; same key while first running -> `409 idempotency_in_progress`; same key with different body/endpoint -> `422 idempotency_mismatch`; 5xx not stored; scope per business+mode. Body max 64 KB (`413 body_too_large`).
- Rate limit: 120 requests/min per key -> `429 rate_limited` with `Retry-After` (seconds). MCP: 120/min per connected assistant/API key, API tool calls count 2.
- IP allowlist for API or webhook source IPs: tidak disebut di docs. Webhook User-Agent: `LayerbeatPay-Webhooks/1`.

## 5. Endpoints (all under https://pay.piti.id, Bearer auth)
Payment object fields: `id, object, business_id, app_id, mode, reference, method, status, currency("IDR"), amount, fee, total, net, fee_payer, refunded_amount, paid_late, review_reason (amount_mismatch|duplicate_payment|refunded_at_issuer|null), description, customer{name,email,phone}, metadata (<=20 keys, 4 KB), return_url, checkout_url, provider_ref, qris{content,expires_at}, va{bank,bank_name,number}, card{issuer}, expires_at, paid_at, created_at, source (api|dashboard|subscription|xendit|duitku), created_by, subscription, lines, splits`.
(https://docs.piti.id/id/api/payments/createPayment/ and sibling pages)

| Method + path | Purpose / key fields |
|---|---|
| `POST /v1/payments` | Create payment. Header `Idempotency-Key` required. Body: `amount` (int, 1000–100000000, required), `reference` (<=64, required), `method` (qris/va/card/any), `va_bank`, `expires_in` (60–2592000), `description` (<=255), `customer{name<=120,email<=120,phone<=120}`, `return_url`, `metadata`, `parent_fee`, `splits[]`. 201 -> payment. |
| `GET /v1/payments` | List, newest first. Query: `status` (pending/paid/expired/failed/refunded), `reference`, `source`, `created_gte/created_lt`, `paid_gte/paid_lt` (RFC 3339), `limit`, `starting_after`. Response `{object:"list", data:[...]}`. |
| `GET /v1/payments/{id}` | Get payment. |
| `POST /v1/payments/{id}/check` | Ask Piti to read status from QRIS issuer now; max once/5 s per payment (else returns as is). |
| `POST /v1/payments/{id}/qris` | Renew QR (see 2). `409 not_qris`, `409 not_payable`. |
| `POST /v1/payments/{id}/simulate` | Test keys only; pay a test payment. |
| `POST /v1/payments/{id}/refunds` | Refund. Header `Idempotency-Key`. Body `reason` (required, 1–256), `amount` (optional int; default = all remaining). 201 refund `{id:"rf_...", object, payment_id, mode, currency, amount, reason, status, created_at, completed_at}`. |
| `GET /v1/payments/{id}/refunds` | List refunds, oldest first. |
| `GET /v1/methods?amount=` | Methods per app: `method, va_bank, name, available, unavailable_reason, min_amount, max_amount, fee, total, net, fee_payer`. |
| `GET /v1/webhooks` | Active webhook URL for key's app+mode (no secret); `404 no_webhook` if none. |
| `POST /v1/webhooks/test` | Send one `webhook.test` now, returns delivery incl. `last_status_code`, `response_body` (<=2 KB). |
| `GET /v1/events`, `GET /v1/events/{id}`, `POST /v1/events/{id}/redeliver` | Event log (filters `type`, `delivery_status` pending/delivered/failed, `payment_id`), each with `delivery{status,attempts,last_status_code,last_error,delivered_at,next_attempt_at}`. |
| `GET /v1/balance` | `payments, fees, refunds, payouts, payout_fees, balance, in_settlement, paid_count`. |
| `GET /v1/revenue?from&to&group_by=day|month|total` | Revenue per period (<=366 days). |
| `GET /v1/metrics?from&to&interval&method&va_bank` | Dashboard metrics. |
| `GET /v1/settlements`, `/v1/settlements/{id}`, `/v1/settlements/{id}/payments` | Settlement objects: `id stl_..., mode, status, settle_date, cutoff, payments, fees, refunds, payout_fee, amount, entry_count, payment_count, payout_account{bank,bank_name,account_number(masked),holder_name}, bank_reference, simulated, schedule`. |
| `POST /v1/billing/plans`, `GET /v1/billing/plans`, `GET/PATCH /v1/billing/plans/{id}` | Recurring plans (name, amount, `interval{unit,count}`, method, usage prices). |
| `POST/GET /v1/billing/subscriptions`, `GET /v1/billing/subscriptions/{id}`, `POST .../{id}/pause`, `/resume`, `/cancel`, `GET .../{id}/usage` | Subscriptions. Each invoice is a normal payment paid by customer (no auto-debit/saved card). |
| `GET/POST /v1/billing/meters`, `GET /v1/billing/meters/{id}`, `POST /v1/billing/usage`, `POST /v1/billing/usage/batch` | Usage metering (e.g. Rp2 per 1.000 tokens). |
| `POST /v1/accounts` (no key), `GET /v1/account`, `POST /v1/account/claim-link` | AI-agent signup of unclaimed test business; claim link 7 days; business expires after 30 days unclaimed; max 100 test payments/24 h until claimed. |
| `GET/POST /v1/merchants`, `GET /v1/merchants/{id}`, `GET/PATCH /v1/merchants/{id}/verification`, `POST /v1/merchants/{id}/verification/documents?kind=`, `POST .../verification/submit`, `PUT /v1/merchants/{id}/payout-account`, `POST /v1/merchants/{id}/agreement/sign-link` | Multi-Merchant onboarding (see 1, 9). Merchant object: `id, parent_id, kind, name, display_name, status (sandbox|live|suspended), verification_status (draft|submitted|approved|rejected), nmid, owner, agreement{number,status parent_to_sign|to_sign|signed,...}`. |

Compat modes: Xendit Invoice API and Duitku API v2 compatible endpoints at the same base URL (swap base URL + keys; Xendit Basic auth with `xnd_development_...`/`xnd_production_...` key and `x-callback-token`; Duitku `merchantCode` `D`+7 chars, `apiKey` 32 hex, MD5 or HMAC-SHA256 signatures). One compat mode per app; it replaces the normal webhook. (https://docs.piti.id/id/compat/xendit/ , /duitku/)

Error format: `{"error":{"code","message","param"?}}`. Decide by `code`.
| HTTP | code | meaning |
|---|---|---|
| 400 | `invalid_request`, `invalid_amount`, `method_unknown`, `idempotency_key_required`, `invalid_occurred_at` | bad input |
| 401 | `unauthorized` | missing/wrong/revoked key |
| 403 | `account_suspended`, `live_not_enabled`, `app_disabled`, `read_only_key`, `refund_not_allowed`, `key_not_allowed`, `claim_required` | |
| 404 | `not_found`, `no_webhook` | |
| 409 | `no_webhook`, `compat_active`, `idempotency_in_progress`, `method_disabled`, `not_payable`, `too_late`, `not_qris`, `method_not_chosen`, `simulation_unavailable`, `not_refundable`, `plan_inactive`, `subscription_*`, `meter_not_on_plan`, `usage_period_closed`, `usage_limit_exceeded`, `app_disabled`, `parent_fee_off`, `kyc_locked`, `payout_account_dashboard`, `agreement_no_link`, `agreement_not_open`, `already_claimed`, `addon_in_use` | |
| 413 | `body_too_large` | |
| 422 | `invalid_amount` (refund > remaining), `idempotency_mismatch`, `insufficient_balance`, `method_unavailable`, `invalid_split` | |
| 429 | `rate_limited` | |
| 500 | `internal_error` | retry same key |
| 502 | `payment_unavailable` | QR/VA could not be created; nothing charged; create a NEW payment with a NEW key |
Retry guidance: timeouts/500/`idempotency_in_progress` -> retry same key; 429 -> wait `Retry-After`; 502 -> do not retry same. Source: https://docs.piti.id/id/errors/

## 6. Webhooks
(https://docs.piti.id/id/webhooks/)
- One webhook URL per app per mode, set in dashboard (Developer -> app -> Webhook); must be `https` (`http` only in test), public address (private/loopback rejected; localhost not allowed -> use tunnel). Signing secret `whsec_...` shown once (owner/admin can re-show, logged); saving a new URL rotates the secret; a `webhook.test` event is sent whenever URL is saved.
- Events: "payment.paid" (may arrive after "payment.expired" if `paid_late: true`), "payment.expired", `refund.succeeded`, `refund.failed`, `invoice.created`, `invoice.skipped`, `subscription.paused|resumed|cancelled|completed|usage_written_off`, `merchant.verification.approved|rejected(note)`, `merchant.agreement.signed`, `merchant.live`, `webhook.test`. No settlement/payout event. No event when customer picks a method for `any`. Ignore unknown types.
- Payload: `POST`, JSON, headers `Content-Type: application/json`, `User-Agent: LayerbeatPay-Webhooks/1`, `LayerbeatPay-Signature: t=1764472542,v1=5f2b6c...e91a`. Body: `{"id":"evt_...","object":"event","type":"payment.paid","mode":"test","created_at":"...","data":{ payment object }}` (e.g. "data.reference", `amount`, `fee`, `net`, `paid_at`, `paid_late`).
- Signature: `v1` = HMAC-SHA256 (key = webhook secret) over the string `t + "." + raw body`, lowercase hex. Verify with raw body, reject if `t` differs >5 minutes from server clock, constant-time compare. Each retry re-signed with a new `t`.
- Expected response: any `2xx` within **10 seconds**; redirects (3xx) count as failure.
- Retry: after 1 min, 5 min, 15 min, 1 h, 3 h, 6 h, 12 h, 24 h (each from previous attempt); after 9 attempts delivery marked `failed`; redeliver via `POST /v1/events/{id}/redeliver` or dashboard. `webhook.test` is never retried. Paused (disabled) apps hold events and send them in order after re-enable.
- Delivery: at least once; ordered by creation but a failed one can arrive after newer ones; dedupe by `event.id`; use `created_at` or GET the payment for truth.
- Node/PHP/Go verification samples given in docs.

## 7. Lifecycle, refunds, cancellation, status checks
- Payment `status`: `pending`, `paid`, `expired`, `failed` (QR could not be created), `refunded` (full amount refunded). "Pembayaran yang sudah lunas tidak pernah dibatalkan, hanya bisa di-refund." No cancel/void endpoint for pending payments is documented (tidak disebut di docs); pending ones expire at `expires_at`. Subscriptions have cancel.
- Paid only after the issuer/bank confirms status paid AND exact amount; different amount or second payment for same bill -> not booked, held for team review (`review_reason`), payment not auto-refunded.
- Late payment: confirmation after `expires_at` still recorded -> `paid` with `paid_late: true` + "payment.paid" event. QRIS customer cannot pay after `expires_at` (no QR valid past it); VA/card confirmations can arrive late.
- Card declined: payment stays `pending`, customer may retry until expiry; no webhook for declined attempts.
- Refunds (https://docs.piti.id/id/payments/refunds/): full or partial, multiple allowed until sum = `amount` (not `total`); `refunded_amount` updates when `succeeded`; payment -> `refunded` when fully refunded. Refund `status`: `pending`, `succeeded`, `failed` (amount can be refunded again). All paid methods refundable (QRIS, VA, card). Live refunds are performed by Piti team via bank transfer ("refund live tetap pending sampai transfernya selesai"); card refund manual too. Funded from unsettled balance ("saldo yang belum di-settle"), else `422 insufficient_balance`; settlement waits while a refund is in progress. Refund window/time limit: tidak disebut di docs. Test: QRIS refund -> `succeeded` immediately; VA test refund stays `pending`.
- Status check: webhooks first; fallback `GET /v1/payments/{id}`, or `POST /v1/payments/{id}/check` (QRIS issuer read; 1 per 5 s). Piti also polls open payments periodically itself.
- Recurring billing: plans/subscriptions generate invoice payments; customer pays each manually (https://docs.piti.id/id/billing/recurring/).

## 8. SDKs, sandbox, limits
- Official SDKs: none documented. The `piti-cli` npm package and agent skills/plugins are "segera hadir" (coming soon; github.com/layerbeat/piti-agent-toolkit planned). (https://docs.piti.id/id/cli/ , /id/agents/skills/ , https://docs.piti.id/llms.txt) Docs give cURL/Node/PHP/Go snippets only.
- MCP server: `https://pay.piti.id/mcp-test` (test) / `https://pay.piti.id/mcp` (live); OAuth "Sign in with Piti"; agents cannot refund/cancel/change settings; can be read-only (https://docs.piti.id/id/agents/mcp/ , /agents/tools/). Machine-readable docs: llms.txt, llms-full.txt, each page `.md`, OpenAPI.
- Sandbox: same host, `lbp_test_` key; `POST /v1/payments/{id}/simulate` (or button on checkout page / dashboard) pays QRIS/VA/card exactly as a real confirmation (webhook fires, balance booked); card simulated with `card.issuer` = `SIMULATOR`; expired payment simulated -> paid with `paid_late: true`; `any` unpicked -> paid as QRIS. Simulate on live -> `409 simulation_unavailable`; non-pending states -> `409 not_payable`. Cannot simulate wrong-amount/double payments or provider failures. Test QR is not a real QRIS; test VA cannot receive transfers. Dashboard "Uji integrasi" checklist. No static list of test card numbers/VA numbers (not needed: simulation).
- Rate limit 120 req/min/key (see 4). IP allowlist: tidak disebut di docs. Uptime/SLA: tidak disebut di docs.

## 9. Compliance, KYC, onboarding
(https://docs.piti.id/id/authentication/ , /id/finance/ , /id/api/merchants/*)
- Live requires "Verifikasi bisnis" in dashboard by the account owner: business data, documents, payout bank account; can be submitted after account email is confirmed; manually reviewed by Piti team. Onboarding duration/SLA: tidak disebut di docs.
- Verification fields (merchant API, same as dashboard form): `business_type` (individual|company), `legal_form` (pt, cv, pt_perorangan, ...), `legal_name`, `owner_name`, `owner_nik` (16 digits, stored encrypted), `birth_date`, `birth_place`, `gender`, `occupation`, `position`, `id_address`, `bo_same`, `bo_name`, `bo_nik`, `description`, `website`, `phone`, `address`, `city`, `province`, `postal_code`, `npwp`, `nib`, `mcc`, `monthly_volume`, `annual_revenue`, `qris_name`, `methods[]`, business/IT/finance contact phone+email.
- Documents (`?kind=`): `ktp`, `npwp`, `nib`, `akta`, `sk_kemenkumham`, `bank_book`, "..." (list not exhaustive; API `missing` names those needed); PDF/JPEG/PNG, <= 5 MB each, akta <= 15 MB; stored encrypted, never returned.
- Payout account name must match KTP (individual) or company name (PT/CV).
- QRIS: BI limit Rp10.000.000 per payment and ban on passing QRIS fee to customer are stated; QRIS MDR percentage: tidak disebut di docs. NMID: merchants have an NMID; partners' NMID registered "ke mitra pembayaran kami".
- Cardholder data never touches merchant or Piti servers (partner-hosted card page) — PCI scope claims beyond that: tidak disebut di docs.
- Agreements: parent "Ketentuan Bisnis Induk"; cabang "Perjanjian Cabang"; mitra "PKS".

## 10. Gaps / unknowns to ask Piti
1. Legal status: is Piti/Layerbeat itself a licensed PJP (BI licence number) or a technical aggregator on a partner PJP/acquirer? Who is merchant of record and named on QRIS (NMID) for standalone merchants vs our platform?
2. QRIS fee/MDR (percentage, and whether it is 0.7% for UMKM or varies by MCC/volume), VA fee per bank, payout (`payout_fee`) amount, Mingguan/Manual payout fee, volume/negotiated pricing, any monthly/setup fee. Only card (2.8% + Rp2.500) is stated.
3. Can the platform (us) onboard sub-merchants fully by API and how long does manual verification of each mitra take (SLA)? Is Multi-Merchant generally available or gated for approval? Parent liability for chargebacks/refunds contractually; platform fee limits (docs: up to 50%).
4. Is QRIS static supported? Static/dynamic per cabang NMID (cabang reuses parent NMID; displayed name = parent's QRIS name) — acceptable for a POS platform with many stores?
5. E-wallet direct (GoPay/OVO/DANA/ShopeePay), retail outlet (Alfamart/Indomaret), PayLater, paylink API: supported or roadmap?
6. Cancel/void of a pending payment via API (to free a cashier terminal), and QRIS expiry minimums for POS (e.g. 5–10 min `expires_in` min is 60 s — confirmed).
7. Refund SLA and limits (time window), automatic refund for mismatched/duplicate payments (`review_reason`) and review turnaround.
8. Webhook source IPs for allowlisting, API IP allowlist, uptime SLA, sandbox/prod status page.
9. Settlement webhook/events, settlement cut-off exact time (docs: cutoff field e.g. 17:00Z = 00:00 WIB), same-day/instant payout option (T+0), per-sub-merchant settlement via platform.
10. Rate-limit increase for platform keys (120/min per key may be low for many POS terminals; 429 handling), idempotency key retention period (not stated), data retention, DPA/PDP compliance, official SDKs, device/terminal (EDC) support, and offline-first handling (callbacks arrive only to server; POS must poll `check`/webhook relay).
