-- Provider accounts of a business (CORE-38, ADR-0023): the Piti sub-merchant of the default account and the
-- encrypted own keys of the module piti_own. Every statement runs in the tenant transaction of the business and
-- still names it, except GetAccountForWebhook (tenant.LookupTx with PaymentAccountID, read only).

-- name: GetAccount :one
select * from payment_provider_accounts where business_id = @business_id and provider_code = @provider_code;

-- name: GetAccountForUpdate :one
select * from payment_provider_accounts where business_id = @business_id and provider_code = @provider_code for update;

-- name: GetAccountForWebhook :one
-- Runs in tenant.LookupTx (policy payment_account_webhook_lookup): the business and keys of an own-keys webhook.
select * from payment_provider_accounts where id = @id and provider_code = @provider_code;

-- name: UpsertAccount :one
-- A new account row, or the existing one untouched (one row per business and provider).
insert into payment_provider_accounts (id, business_id, provider_code, status)
values (@id, @business_id, @provider_code, 'pending')
on conflict (business_id, provider_code) do update set updated_at = payment_provider_accounts.updated_at
returning *;

-- name: SetAccountMerchant :one
-- Stores the Piti sub-merchant state (platform account). status follows the merchant: active once it is live or sandbox.
update payment_provider_accounts set
    merchant_ref = @merchant_ref, merchant_kind = @merchant_kind, merchant_status = @merchant_status,
    verification_status = @verification_status, agreement_status = sqlc.narg('agreement_status'), nmid = sqlc.narg('nmid'),
    mode = @mode, status = @status, last_synced_at = now(), updated_at = now()
where business_id = @business_id and provider_code = @provider_code
returning *;

-- name: SetAccountCredentials :one
-- Encrypted own keys (module piti_own). The plaintext never reaches this statement.
update payment_provider_accounts set
    credentials_ciphertext = @credentials_ciphertext, webhook_secret_ciphertext = sqlc.narg('webhook_secret_ciphertext'),
    credentials_key_id = @credentials_key_id, api_key_last4 = @api_key_last4, mode = @mode,
    status = @status, updated_at = now()
where business_id = @business_id and provider_code = @provider_code
returning *;

-- name: ClearAccountCredentials :one
update payment_provider_accounts set
    credentials_ciphertext = null, webhook_secret_ciphertext = null, credentials_key_id = null, api_key_last4 = null,
    mode = null, status = 'suspended', updated_at = now()
where business_id = @business_id and provider_code = @provider_code
returning *;

-- name: SetAccountStatus :exec
update payment_provider_accounts set status = @status, updated_at = now()
where business_id = @business_id and provider_code = @provider_code;

-- name: SetAccountRegisteredBy :exec
update payment_provider_accounts set registered_by_user = @user_id, updated_at = now()
where business_id = @business_id and provider_code = @provider_code and registered_by_user is null;

-- name: UserHasVerifiedContact :one
-- A user may register a sub-merchant only with a verified email or phone (CORE-38 review 10).
select (email_verified_at is not null or phone_verified_at is not null)::boolean as verified, (disabled_at is null)::boolean as active
from users where id = @id;
