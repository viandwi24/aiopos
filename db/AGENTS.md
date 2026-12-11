# db

PostgreSQL 18 (`docs/decisions/0003-postgres-rls-shared-schema.md`). Local server: `compose.yaml`.

- `migrations/NNNN_<slug>.sql` — forward only. A merged migration is never edited (hook-blocked);
  write a new one. Expand first; drop or rename in a later release. Use the `db-migration` skill.
- Every business table: `business_id`, `unique (business_id, id)`, composite foreign keys,
  `enable` + `force row level security`, a policy on `app.business_id`, an isolation test, and
  indexes that start with `business_id`.
- `0001_schema.sql` + `0002_rls.sql` are `docs/architecture/schema.sql` split in two (size budget),
  byte for byte (a test enforces it). Later changes are new files, and the doc is updated to match
  in the same PR.
- `0003_platform.sql` creates role `pos_app` (the runtime role, no ownership, no BYPASSRLS), its
  grants and `idempotency_keys` (platform table, not tenant: scope is a hash of the caller).
- `0004_auth.sql` adds `users.email_verified_at`, `sessions`, `otp_challenges`, `auth_attempts` (global
  tables, no RLS; listed as exempt with a reason in the isolation test) and three **read-only** lookup
  policies (`FOR SELECT`) so login can find a user's memberships, businesses and a device by token
  hash before the business is known (`tenant.LookupTx`). Like 0003 it is not mirrored in `schema.sql`,
  which stays equal to 0001 + 0002.
- `0005_change_log_order.sql` adds a `before insert` trigger on `change_log` that takes a per-business
  advisory lock and then draws `seq`, so commit order equals `seq` order and a pulling device never
  skips a late commit. Write `change_log` late in a transaction: the lock is held until commit.
- `0006_events_modules.sql` adds `outbox_events.tx_id` (xid8, the dispatcher's ordering horizon), a
  `unique (business_id, id)` for composite keys, the SELECT-only policy `outbox_scan` (unpublished rows,
  `app.scan_outbox`, set only by `tenant.ScanTx`), `event_deliveries` (one row per event and subscriber,
  RLS forced) and `jsonb_typeof(ext) = 'object'` checks on orders, order_lines and payments. Not mirrored
  in `schema.sql`.
- `0015_open_bills_split_stream.sql`: `orders.label_at`, `rounding_adjust`, status `split`;
  `order_lines.qty_at`/`note_at`; `order_line_changes` (append-only) and `open_order_claims`; trigger
  `orders_open_change_log` (open bills → `change_log` entity `open_order`) and `change_log_notify`
  (`pg_notify('pos_stream')` for SSE). Spec: `docs/specs/sales.md` "Tagihan terbuka lewat sinkron".
- `0020_customers_receivables.sql`: `customers.field_at`/`phone_conflict`/`updated_at` (no delete),
  `receivables.over_limit`/`written_off_*`/`updated_at` with guard trigger `receivables_guard` (no delete;
  only `paid_amount` grows and status leaves `open` once), payment method `receivable` (Kasbon) for every
  business, `change_log` backfill for customers and open receivables. Spec: `docs/specs/customers.md`.
- `0024_stock_opname_late_sync.sql`: widens `stock_movements_reason_check` with `opname_late_sync`
  (cancels a sale/void/refund movement that synced after a finished count had already seen it).
  Spec: `docs/specs/stock.md` "Opname dan sinkron terlambat".
- `0034_multi_outlet.sql`: `variant_outlet_prices` (optional price override per outlet and variant), `stock_transfers`,
  `stock_transfer_lines`, `stock_transfer_receipts` (transfer document; receipts and transfers are never deleted by
  trigger). Cross-column rules (from <> to, received <= sent) live in the service because the isolation generator
  cannot seed them. Specs: `docs/specs/stock.md` and `docs/specs/catalog.md` (PKG-01).
- `0036_attendance.sql`: module staff.attendance. `staff_attendance_settings`, `staff_attendance_schedules` (one shift per staff per
  day, plain configuration) and `staff_attendance_events` (clock rows, append-only by trigger `forbid_change`; a manager correction is a
  new row with `corrects_id`, unique per corrected row). Triggers write `change_log` for the entities `staff_attendance_status` and
  `staff_attendance_settings`. Spec: `docs/specs/modules/staff-attendance.md`.
- `0044_discount_presets.sql` (PAR-02): `discount_presets`, ready-made discounts (kind percent|amount, value in basis points or rupiah, scope
  order|line|both, enabled, sort). Never deleted (trigger `forbid_change` on delete, `archived_at` retires one). Pure data: the server never reads it
  when it checks a sale. The cross-column check `kind <> 'percent' or value <= 10000` may need a `dbtest.DefaultOverrides` entry. Spec: `docs/specs/sales.md` (CORE-12).
- `0046_customer_imports.sql` (PAR-04): `customer_imports`, one row per committed customer import (file sha256, mode, `on_existing`, counts, who). Append-only
- `0047_units.sql` (PAR-06): module `retail.units`. `units_variants` (base unit name), `units_variant_units` (extra units with factor in thousandths), `units_price_tiers` (wholesale tiers by quantity) and `units_order_lines` (append-only: the unit a sold line used). Widens `stock_movements_reason_check` with `unit_sale` and `unit_return`. Spec: `docs/specs/modules/retail-units.md`.
  (`forbid_change`), RLS. Customers themselves are written through `customers`; the import never touches `receivables`. Spec: `docs/specs/customers.md`.
- `0045_finance.sql`: `finance_categories` (7 default categories per business through trigger `business_settings_finance_categories`,
  backfilled for existing businesses; never deleted) and `finance_entries` (income and expense outside a shift; append-only by trigger
  `forbid_change`; a correction is a new row with `voids_entry_id`, unique so an entry is reversed once; `category_id` and `kind` must agree
  through a composite foreign key). Spec: `docs/specs/finance.md`.
- `0043_files.sql`: `files` (uploaded product photos and logos; never deleted, only `archived_at` moves, guard trigger
  `files_guard`), `products.image_file_id`, `business_settings.logo_file_id` and `storage_quota_bytes` (default 500 MB). Triggers keep
  the kind right (`product_image` for a product, `logo` for the settings, active only) and archive the file a product or the logo
  stops using. The isolation generator needs `files.sha256` in `dbtest.DefaultOverrides`. Spec: `docs/specs/platform.md` "Penyimpanan berkas".
- `0049_staff_commission.sql` (PAR-09): module staff.commission. `commission_groups` (default `rate_bp`, archived not deleted), `commission_rules`
  (scope all|category|product, unique per group and target; `target_id` null only for all, checked by the service), `commission_members` (staff in a
  group for a range of local dates), `commission_ledger` (append-only by `forbid_change`; a refund is a negative row; `source_key` makes the event
  handlers idempotent). Spec: `docs/specs/modules/staff-commission.md`.
- `0050_receipt_reviews.sql` (PAR-10): `receipt_reviews` (one per order, rating 1..5, comment 500, nickname 40; never deleted or edited: guard trigger lets only
  `hidden_at`/`hidden_reason`/`hidden_by` change, once) and `business_settings.receipt_reviews_enabled` (default false). RLS by business; the public
  path finds the business through `receipt_token_lookup` of 0022. Spec: `docs/specs/receipts.md` "Ulasan".
- `0048_price_types.sql` (PAR-07): module `retail.price_types`. `pricetypes_types` (archived, never deleted), `pricetypes_variant_prices` (a cleared price is archived so devices hear it), `pricetypes_customer_types` (the customer's type; replaces the planned `customers.type_id` so the module never writes a core table) and `pricetypes_order_tags` (append-only by `forbid_change`, one per order). Spec: `docs/specs/modules/retail-price-types.md`.
- `0052_attendance_location.sql` (PAR-14): `staff_attendance_settings.attendance_radius_m` (20 to 300, default 100), `staff_attendance_locations` (outlet coordinates, in the module so no core table changes) and `staff_attendance_events.distance_m`/`outside_radius` (both null or both set; only the tablet-measured distance is stored, never staff coordinates). Spec: `docs/specs/modules/staff-attendance.md`.
- `0053_qr_order_advanced.sql` (PAR-11): module fnb.qr_order. `fnb_qr_settings` gets `token_ttl_hours` (3, 6, 12, 24; null = no expiry, counted from `fnb_qr_tables.rotated_at`), `pay_mode` (`later|now`) and `category_filter`; `fnb_qr_categories` (chosen categories) and `fnb_qr_sold_out` ("Habis" products) are switch rows removed when unticked (they hold no money). `fnb_qr_orders` gets `pay_mode`, `payment_status` (`none|awaiting|paid`), the frozen `total`/`service_charge`/`tax`/`rounding`, the server-assigned `bill_id` (the bill the till will make; the QRIS intent is made for it) and `intent_id`; a check keeps a pay-now row complete. No payment row is made here: the till writes the ordinary QRIS payment with the intent. Spec: `docs/specs/modules/fnb-qr-order.md`.
- `0051_purchasing_returns.sql` (PAR-13): module inventory.purchasing. `purchase_returns` and `supplier_credits` (never deleted; guard triggers), `purchase_return_lines`, `supplier_credit_uses` (append-only), `purchasing_settings` (cost_method), `purchasing_variant_costs` (average_cost). Widens the `stock_movements.reason` check with `purchase_return` and `supplier_payments.method` with `credit`: later migrations that rewrite either list must keep these values.
- The runner (`internal/platform/db`, started by the API) records a checksum per file in
  `schema_migrations`, takes an advisory lock, runs each file in one transaction and stops if an
  applied file was edited or the database is newer than the binary.
- `seed/demo` — one café and one shop with 30 days of sales. `seed/load` — pilot-size generator.

Status: the draft schema was RLS-tested on PostgreSQL 16 (6 Dec 2026) and re-tested on 18.7
(8 Dec 2026, `internal/platform/tenant`, results in `docs/architecture/multitenancy.md` section 9).

Isolation tests are generated from the catalog (`dbtest.LoadCatalog`, `dbtest.Generator`): a new
tenant table is covered without writing fixtures. A table with no RLS fails
`TestEveryTableIsProtectedOrExempt` unless it is global by design and listed in `exempt` with a
reason. A new check constraint the generator cannot read (regex, cross-column) shows up as a seed
error naming the column: add it to `dbtest.DefaultOverrides`.
- `0058_accounting_sync.sql` (PAR-21): module finance.accounting. `accounting_sync_connections` (one per business; the provider key sealed in `sealed_key`), `accounting_sync_account_map`, `accounting_sync_pushes` (one row per journal entry, unique per entry; never deleted by trigger `forbid_change`, status moves). Widens `accounting_entries.source_type` with `purchase_return` (migrations that rewrite the list must keep it). Spec: `docs/specs/modules/finance-accounting.md` "Sambungan eksternal".
- `0054_loyalty_advanced.sql` (PAR-12): `loyalty_point_rules` (poin per produk atau kategori, unik per sasaran yang belum diarsipkan), `loyalty_rewards` (hadiah barang per varian), dan `loyalty_balances.active` (member nonaktif). Dua tabel baru ber-RLS; dbtest/rowgen punya override untuk `loyalty_point_rules`. Spec: `docs/specs/modules/loyalty-promo.md`.
- `0055_storefront.sql` (PAR-18): module sales.storefront. `storefront_settings` (one per business; unique public `slug`, outlet, switches, shop and link-page texts), `storefront_products` (catalog choice, description, weight), `storefront_orders` (status moves forward only and money, ids, token hash, bill id never change: guard trigger; never deleted), `storefront_order_lines` and `storefront_order_events` (append-only), `storefront_buyers` (recipient, phone, address apart from the order, blanked by the retention job), `storefront_links` (link page, click counter). `token_hash` stores the SHA-256 of the buyer's tracking token, never the token. Lookup policies by `app.store_slug` and `app.store_order_token_hash` for the public pages; dbtest/rowgen has an override for `storefront_orders_token_hash_check`. Spec: `docs/specs/modules/sales-storefront.md`.
- `0056_storefront_shipping.sql` (PAR-18): `storefront_rates` (own-courier fee per city, archived not deleted), `storefront_shipments` (one per shipped order: provider ref, tracking number, status that only moves forward, mock rates flagged `sample`), `storefront_shipment_events` (append-only, the courier webhook's idempotency key). Lookup policy by `app.store_shipment_ref` for the signed courier webhook. Spec: same.
- `0057_account_receipt_advanced.sql` (PAR-19): tujuan OTP `change_contact`, tujuh kolom `business_settings.receipt_*` (saklar struk lanjutan dan awalan nomor), `customers.address`. Tanpa tabel baru. Spec: `docs/specs/receipts.md`, `docs/specs/tenancy.md`.
- `0059_taxes_and_fees.sql` (PAR-16): `business_settings.tax_name/extra_taxes/fees` (jsonb, daftar pajak dan biaya tambahan; tanpa tabel baru), `orders.fee_total/charges` dan `refunds.fee_total/charges` (jumlah per pajak dan biaya; kolom tambahan saja, baris lama bernilai 0 dan `{}`), `fnb_qr_orders.pay_pricing` (blok tarif saat total bayar sekarang dikutip). Spec: `docs/specs/sales.md` CORE-13, `docs/specs/reports.md`.
- `0060_purchasing_invoice_scans.sql` (PAR-22): module inventory.purchasing. `purchasing_invoice_scans` (faktur foto atau PDF, hasil bacaan `result` tidak berubah, `lines` salinan kerja; tidak dihapus, `converted` dan `discarded` akhir lewat pemicu guard). Satu tabel baru ber-RLS; dbtest/rowgen punya override untuk `purchasing_invoice_scans`. Spec: `docs/specs/modules/inventory-purchasing.md`.
- `0061_retail_bundles.sql` (PAR-17): module `retail.bundles`. `bundles_products` (a product that is a bundle; `archived_at` releases it), `bundles_items` (components: variant and whole quantity per bundle, replaced as a whole), `bundles_order_lines` (append-only copy of what a sold bundle line was made of, with each component's cost then; its id is the key of the component's stock movement, `forbid_change`), RLS. Widens `stock_movements_reason_check` with `bundle_sale` and `bundle_return` (the list now also holds `purchase_return` from 0051: a later widening must keep every reason). Spec: `docs/specs/modules/retail-bundles.md`.
- `0062_imei.sql` (PAR-20): module retail.imei. `imei_variants` (varian bernomor), `imei_units` (satu baris per unit; nomor unik per usaha; status `in_stock|sold|returned`, `sold` iff ada acuan pesanan dan baris), `imei_events` dan `imei_order_lines` (fakta, append-only lewat `forbid_change`). Empat tabel baru ber-RLS; tes isolasi dibangkitkan tanpa override. Spec: `docs/specs/modules/retail-imei.md`.
- `0063_small_batch.sql` (PAR-23): `customers.member_token_hash` (SHA-256 hex token kartu member QR, unik per usaha; token tidak pernah disimpan) dan `member_token_set_at`; tabel global `billing_bundles` (durasi bulan dan potongan basis poin untuk bundel langganan, kosong sampai Q8, `pos_app` hanya SELECT, terdaftar di `exempt` tes isolasi dan `configTables` dbtest). Tanpa tabel bertenant baru. Spec: `docs/specs/customers.md`, `docs/specs/billing.md`.
- `0064_business_setup.sql` (CORE-37): `business_setup` (satu baris per usaha, kunci utama `business_id`; `status`, `step`, `subtype`, `answers` jsonb (domain: JSON ringkas paling besar 6 KB; check DB 16 KB karena `jsonb::text` menambah spasi), `version` kunci optimistis), RLS. Tabel konfigurasi biasa (diubah di tempat), tanpa pemicu guard sehingga reset seed tidak berubah; tes isolasi dibangkitkan tanpa override. Spec: `docs/specs/onboarding-quick-setup.md`.
- `0065_storefront_pricing_stock_map.sql` (PAR-18): `storefront_orders.pricing` (jsonb, salinan tarif saat dipesan; pemicu guard diganti agar tidak berubah), `storefront_stock_holds` (cadangan stok per pesanan dan varian, tidak dihapus, `released_at` sekali, RLS), `storefront_settings.latitude/longitude` (titik peta, keduanya atau tidak sama sekali). Spec: `docs/specs/modules/sales-storefront.md`.
- `0066_bundle_versions_imei_transfer.sql` (PAR-17/PAR-20): `bundles_versions` and `bundles_version_items` (immutable content versions of a bundle, one per save or removal, `forbid_change`, RLS; backfilled from the current bundles), and `imei_events.from_outlet_id/transfer_id` plus event `transferred`. Spec: `docs/specs/modules/retail-bundles.md`, `retail-imei.md`.
- `0068_fee_flag_unit_outlet_prices.sql` (PAR-16/PAR-06): `products.fee_flag` and `order_lines.fee_flag` (boolean, default false; the line copies the product flag when sold), and `units_outlet_prices` (price of an extra unit at one outlet, PK `(business_id, outlet_id, unit_id)`, RLS). Spec: `docs/specs/sales.md` CORE-13, `docs/specs/modules/retail-units.md`.
- `0069_mdr_commission_advanced.sql` (PAR-23/PAR-09): `payment_mdr_rates` (MDR the owner types per payment method with an effective date; append-only, never prefilled), `commission_tiers` (monthly bonus targets per group, configuration), `commission_line_staff` (staff who did an order line, append-only) and `commission_payouts` (commission paid out per month; append-only, a correction is a negative row with `reverses_id`). Four new RLS tables; the service enforces `period` = first of month and the sign of `amount` against `reverses_id`. Spec: `docs/specs/payments.md`, `docs/specs/modules/staff-commission.md`.
- `0070_commission_tier_versions.sql` (review finding 3): `commission_tiers.effective_from` and `commission_tier_sets` (one row per version of a group's tiers, so an empty version is representable). Saving tiers writes a version effective from the current month; a month reads the latest version at or before it. Replaces the unique key `(group, min_base)` by `(group, effective_from, min_base)`. Spec: `docs/specs/modules/staff-commission.md`.
- `0071_piti_gateway.sql` (CORE-38): `payment_provider_accounts` gains sealed credentials (`credentials_ciphertext`, `webhook_secret_ciphertext`, `credentials_key_id`, `api_key_last4`), Piti sub-merchant state (`mode`, `merchant_kind`, `merchant_status`, `verification_status`, `agreement_status`, `nmid`, `last_synced_at`), a unique `(provider_code, merchant_ref)` index, and a select-only lookup policy on `app.payment_account_id` so the own-keys webhook can find its account before a business is known.
- `0072_provider_refunds.sql` (CORE-38): `payment_provider_refunds`, the queue and ledger of asking a provider to give QRIS money back after a recorded refund (id = idempotency key, unique per refund and charge; status moves, so not append-only, the money record stays `refund_payments`), plus the select-only scan policy and `scan_provider_refund_due_businesses()` for the job. Same file (unmerged, edited in place): refund `attempt`/`definite`/`retried`, `payment_provider_accounts.registered_by_user`, `payment_intents.qr_expires_at`, and the SECURITY DEFINER scans `scan_piti_accounts_due`, `piti_merchant_business`, `count_piti_registrations`, `scan_pending_intent_businesses` with their select-only policies.
