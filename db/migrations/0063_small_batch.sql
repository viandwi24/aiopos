-- 0063: PAR-23, a small batch of P3 items. Expand only.
--   1. Member card (S8): a random token per customer on a QR card. Only the SHA-256 (hex) is stored, so a
--      database copy cannot print a card; the device receives the hash (DeviceCustomer.member_hash) and
--      matches a scanned token locally, offline. Issuing again replaces the hash and so voids the old card.
--   2. Subscription bundles (B4): the structure only. No row is seeded: durations and discounts are data
--      the platform admin fills once Q8 is answered (docs/delivery/open-questions.md), like billing_plans.
-- The direct stock transfer (C6), the promo file (M2) and the cash basis (D2) need no schema change.

-- 1. Member card.
alter table customers add column member_token_hash text check (member_token_hash is null or member_token_hash ~ '^[0-9a-f]{64}$');
alter table customers add column member_token_set_at timestamptz;
create unique index customers_member_token on customers (business_id, member_token_hash)
    where member_token_hash is not null;

-- 2. Subscription bundles: global configuration, read by every business, written only by the platform admin
--    (pos_app has SELECT only). discount_bps is basis points off the monthly total (1% = 100); null means
--    "belum ditetapkan" and the bundle is not offered.
create table billing_bundles (
    months        integer primary key check (months between 2 and 60),
    discount_bps  integer check (discount_bps is null or discount_bps between 0 and 10000),
    updated_at    timestamptz not null default now()
);
revoke insert, update, delete, truncate on billing_bundles from pos_app;
