-- CORE-38 (ADR-0023): Piti as the default gateway and the module "Piti milik sendiri".
--
-- payment_provider_accounts gets:
--  * the business's OWN gateway keys, encrypted with AES-256-GCM under the master key of the server
--    (PAYMENT_CREDENTIALS_KEY; credentials_key_id names the key used, so the master key can rotate).
--    Only the last 4 characters of the API key are readable as plain text. The platform key of the
--    default "piti" account never touches the database.
--  * the Piti sub-merchant state of the default account (kind, status, verification, agreement, NMID),
--    refreshed from Piti on demand.
-- Expand only: every new column is nullable (or has a default), nothing is dropped or renamed.

alter table payment_provider_accounts
    add column credentials_ciphertext     bytea,
    add column webhook_secret_ciphertext  bytea,
    add column credentials_key_id         text,
    add column api_key_last4              text,
    add column mode                       text,
    add column merchant_kind              text,
    add column merchant_status            text,
    add column verification_status        text,
    add column agreement_status           text,
    add column nmid                       text,
    add column last_synced_at             timestamptz,
    add column updated_at                 timestamptz not null default now();

alter table payment_provider_accounts
    add constraint payment_provider_accounts_mode_check check (mode is null or mode in ('test', 'live')),
    add constraint payment_provider_accounts_kind_check check (merchant_kind is null or merchant_kind in ('cabang', 'mandiri')),
    add constraint payment_provider_accounts_mstatus_check check (merchant_status is null or merchant_status in ('sandbox', 'live', 'suspended')),
    add constraint payment_provider_accounts_verif_check check (verification_status is null or verification_status in ('draft', 'submitted', 'approved', 'rejected')),
    add constraint payment_provider_accounts_agreement_check check (agreement_status is null or agreement_status in ('parent_to_sign', 'to_sign', 'signed')),
    add constraint payment_provider_accounts_last4_check check (api_key_last4 is null or char_length(api_key_last4) = 4),
    -- Keys are stored whole or not at all: ciphertext and key id go together, and the webhook secret needs the API key.
    add constraint payment_provider_accounts_credentials_check check (
        (credentials_ciphertext is null) = (credentials_key_id is null)
        and (credentials_ciphertext is not null or webhook_secret_ciphertext is null));

-- One Piti sub-merchant id belongs to one business.
create unique index payment_provider_accounts_merchant_ref
    on payment_provider_accounts (provider_code, merchant_ref) where merchant_ref is not null;

-- A webhook of an own-keys account arrives at /v1/webhooks/payments/piti/{account_id} before the business is
-- known. The handler finds the account (and its encrypted secret) through this read-only lookup
-- (tenant.LookupTx with PaymentAccountID); the business comes from the row, never from the body. Then the
-- work runs in tenant.Tx of that business. SELECT only: nothing can be changed through it.
drop policy if exists payment_account_webhook_lookup on payment_provider_accounts;
create policy payment_account_webhook_lookup on payment_provider_accounts for select
    using (id::text = nullif(current_setting('app.payment_account_id', true), ''));
