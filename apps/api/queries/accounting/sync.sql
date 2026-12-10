-- External accounting connection (PAR-21). The provider key is sealed by the service; these queries only move bytes.

-- name: SyncGetConnection :one
select business_id, provider, label, sealed_key, key_hint, mock_mode, push_from,
       last_test_at, last_test_ok, last_test_error, created_at, updated_at
from accounting_sync_connections
where business_id = @business_id;

-- name: SyncUpsertConnection :exec
insert into accounting_sync_connections (business_id, provider, label, sealed_key, key_hint, push_from, created_by)
values (@business_id, @provider, @label, @sealed_key, @key_hint, @push_from, @created_by)
on conflict (business_id) do update
   set provider = excluded.provider, label = excluded.label, sealed_key = excluded.sealed_key,
       key_hint = excluded.key_hint, last_test_at = null, last_test_ok = null, last_test_error = null, updated_at = now();

-- name: SyncDeleteConnection :exec
delete from accounting_sync_connections where business_id = @business_id;

-- name: SyncSetTestResult :exec
update accounting_sync_connections
   set last_test_at = @at, last_test_ok = @ok, last_test_error = sqlc.narg('error')::text, updated_at = now()
where business_id = @business_id;

-- name: SyncSetMockMode :exec
update accounting_sync_connections set mock_mode = @mock_mode, updated_at = now() where business_id = @business_id;

-- name: SyncListMappings :many
-- Every active account with the provider's code for it (empty when not mapped yet).
select a.id as account_id, a.code, a.name, a.type, coalesce(m.external_code, '')::text as external_code
from accounting_accounts a
left join accounting_sync_account_map m on m.business_id = a.business_id and m.account_id = a.id
where a.business_id = @business_id and a.archived_at is null
order by a.code;

-- name: SyncAccountExists :one
select count(*)::bigint from accounting_accounts where business_id = @business_id and id = @id;

-- name: SyncUpsertMapping :exec
insert into accounting_sync_account_map (business_id, account_id, external_code)
values (@business_id, @account_id, @external_code)
on conflict (business_id, account_id) do update set external_code = excluded.external_code, updated_at = now();

-- name: SyncDeleteMapping :exec
delete from accounting_sync_account_map where business_id = @business_id and account_id = @account_id;

-- name: SyncEnqueue :execrows
-- Entries on or after the day the connection was made that have no push row yet. The unique (business, entry)
-- makes this safe to repeat and safe for two workers at once.
insert into accounting_sync_pushes (id, business_id, entry_id)
select uuidv7(), e.business_id, e.id
from accounting_entries e
where e.business_id = @business_id and e.entry_date >= @push_from
  and not exists (select 1 from accounting_sync_pushes p where p.business_id = e.business_id and p.entry_id = e.id)
order by e.occurred_at, e.id
limit @max_rows
on conflict (business_id, entry_id) do nothing;

-- name: SyncClaim :many
-- Claims pending pushes that are due, oldest entry first: they move to 'sending' and the claim commits at once, so the
-- provider is called with no lock and no transaction open. skip locked keeps two passes off the same row.
with picked as (
    select p.id
    from accounting_sync_pushes p
    join accounting_entries e on e.business_id = p.business_id and e.id = p.entry_id
    where p.business_id = @business_id and p.status = 'pending'
      and (p.next_attempt_at is null or p.next_attempt_at <= @now::timestamptz)
    order by e.occurred_at, p.id
    limit @max_rows
    for update of p skip locked
), claimed as (
    update accounting_sync_pushes p
       set status = 'sending', sending_at = @now::timestamptz, updated_at = @now::timestamptz
      from picked
     where p.business_id = @business_id and p.id = picked.id
    returning p.id, p.entry_id, p.attempts
)
select c.id, c.entry_id, c.attempts, e.entry_date, e.occurred_at, e.source_type, e.source_id, e.kind, e.memo
from claimed c
join accounting_entries e on e.business_id = @business_id and e.id = c.entry_id
order by e.occurred_at, c.id;

-- name: SyncRecoverStale :execrows
-- A 'sending' push whose pass died (crash, failed commit) goes back for a retry once sending_at is older than the
-- cutoff; the lost attempt counts. The provider answers the same reference for the same idempotency key, so a push that
-- did reach it is not doubled. Attempts used up -> failed.
update accounting_sync_pushes
   set status = case when attempts + 1 >= @max_attempts::int then 'failed' else 'pending' end,
       attempts = attempts + 1, last_error = 'Tidak ada jawaban dari penyedia, diulang otomatis',
       next_attempt_at = null, sending_at = null, updated_at = @now::timestamptz
where business_id = @business_id and status = 'sending' and sending_at < @cutoff::timestamptz;

-- name: SyncEntryLines :many
select l.entry_id, l.line_no, l.account_id, a.code, a.name, l.debit, l.credit, l.memo,
       coalesce(m.external_code, '')::text as external_code
from accounting_lines l
join accounting_accounts a on a.business_id = l.business_id and a.id = l.account_id
left join accounting_sync_account_map m on m.business_id = l.business_id and m.account_id = l.account_id
where l.business_id = @business_id and l.entry_id = any(@entry_ids::uuid[])
order by l.entry_id, l.line_no;

-- name: SyncMarkSent :execrows
-- Only a push still 'sending': after a stale recovery another turn may own it, and the late answer of this one must not overwrite it.
update accounting_sync_pushes
   set status = 'sent', attempts = attempts + 1, last_error = null, external_ref = @external_ref,
       payload = @payload::jsonb, pushed_at = @at, updated_at = @at, sending_at = null, next_attempt_at = null
where business_id = @business_id and id = @id and status = 'sending';

-- name: SyncMarkFailed :execrows
-- Guarded by status = 'sending' like SyncMarkSent (0 rows: someone else owns the push now).
-- A failed attempt: another try is scheduled at next_attempt_at, or 'failed' when attempts are used up.
update accounting_sync_pushes
   set status = case when attempts + 1 >= @max_attempts::int then 'failed' else 'pending' end,
       attempts = attempts + 1, last_error = @last_error,
       next_attempt_at = case when attempts + 1 >= @max_attempts::int then null else @next_attempt_at::timestamptz end,
       sending_at = null, updated_at = @at
where business_id = @business_id and id = @id and status = 'sending';

-- name: SyncMarkFailedFinal :execrows
-- A problem a retry cannot fix (an unmapped account): failed at once, waiting for a person.
update accounting_sync_pushes
   set status = 'failed', attempts = attempts + 1, last_error = @last_error, next_attempt_at = null, sending_at = null, updated_at = @at
where business_id = @business_id and id = @id and status = 'sending';

-- name: SyncRetry :execrows
-- Failed pushes go back to pending; id = null means every failed push.
update accounting_sync_pushes
   set status = 'pending', attempts = 0, last_error = null, next_attempt_at = null, sending_at = null, updated_at = now()
where business_id = @business_id and status = 'failed' and (sqlc.narg('id')::uuid is null or id = sqlc.narg('id')::uuid);

-- name: SyncCounts :many
select status, count(*)::bigint as n from accounting_sync_pushes where business_id = @business_id group by status;

-- name: SyncListPushes :many
select p.id, p.entry_id, p.status, p.attempts, p.last_error, p.external_ref, p.pushed_at, p.created_at,
       e.entry_date, e.source_type, e.kind, e.memo,
       coalesce((select sum(l.debit) from accounting_lines l where l.business_id = e.business_id and l.entry_id = e.id), 0)::bigint as total
from accounting_sync_pushes p
join accounting_entries e on e.business_id = p.business_id and e.id = p.entry_id
where p.business_id = @business_id and (sqlc.narg('status')::text is null or p.status = sqlc.narg('status')::text)
order by e.entry_date desc, e.occurred_at desc, p.id desc
limit @max_rows;

-- name: ReturnForJournal :one
-- Purchasing (PAR-13): a return to a supplier that was sent. Read only; the tables belong to that module.
select r.id, r.outlet_id, r.number, r.total, r.sent_at,
       (r.sent_at at time zone b.timezone)::date as local_date
from purchase_returns r join businesses b on b.id = r.business_id
where r.business_id = @business_id and r.id = @id and r.status = 'sent' and r.sent_at is not null;

-- name: PendingReturns :many
select r.id from purchase_returns r
where r.business_id = @business_id and r.status = 'sent' and r.sent_at >= @since and r.total > 0
  and not exists (select 1 from accounting_entries e where e.business_id = r.business_id
                  and e.source_type = 'purchase_return' and e.source_id = r.id and e.kind = 'post')
order by r.sent_at, r.id
limit @max_rows;
