-- Provider settlement data (PKG-03): batches, lines and the notes that settle a mismatch.

-- name: ExistingSettlementLines :many
select provider_ref, gross, fee, net, settlement_date, paid_at
from payment_settlement_lines
where business_id = @business_id and provider_code = @provider_code and provider_ref = any(@refs::text[]);

-- name: InsertSettlementBatch :exec
insert into payment_settlement_batches (id, business_id, provider_code, source, period_from, period_to,
    line_count, gross_total, fee_total, net_total, imported_by)
values (@id, @business_id, @provider_code, @source, @period_from, @period_to,
    @line_count, @gross_total, @fee_total, @net_total, @imported_by);

-- name: InsertSettlementLine :exec
insert into payment_settlement_lines (id, business_id, batch_id, provider_code, provider_ref, paid_at,
    settlement_date, gross, fee, net)
values (@id, @business_id, @batch_id, @provider_code, @provider_ref, @paid_at, @settlement_date, @gross, @fee, @net);

-- name: ListSettlementBatches :many
select * from payment_settlement_batches
where business_id = @business_id
  and (sqlc.narg('provider_code')::text is null or provider_code = sqlc.narg('provider_code')::text)
order by imported_at desc, id desc
limit 100;

-- name: ListInboxPayloads :many
-- The processed notifications of one business and provider: the mock providers' own ledger. The
-- inbox is global (no RLS), so the business filter is the only fence and must stay.
select payload from payment_webhook_inbox
where business_id = @business_id and provider_code = @provider_code and signature_valid and processed_at is not null
order by received_at desc
limit 5000;

-- name: InsertReconciliationNote :exec
insert into payment_reconciliation_notes (id, business_id, provider_code, provider_ref, status, note,
    intent_id, payment_id, order_id, created_by)
values (@id, @business_id, @provider_code, @provider_ref, @status, @note,
    sqlc.narg('intent_id'), sqlc.narg('payment_id'), sqlc.narg('order_id'), @created_by);

-- name: GetReconciliationNote :one
select * from payment_reconciliation_notes where business_id = @business_id and id = @id;

-- name: GetReconciliationRow :one
select * from payment_reconciliation
where business_id = @business_id and provider_code = @provider_code and provider_ref = @provider_ref;

-- name: ListReconciliation :many
-- The match of POS intents and settlement lines, newest first, with the latest note of each. All
-- filters apply after the join, so a line is never "missing in POS" only because its intent is out of range.
-- last_note is empty and last_note_at is the epoch when note_count is 0 (sqlc cannot see a lateral join's nulls).
select r.*, coalesce(n.note, '')::text as last_note, coalesce(n.created_at, 'epoch'::timestamptz)::timestamptz as last_note_at,
       coalesce(n.cnt, 0)::int as note_count,
       count(*) over ()::bigint as total
from payment_reconciliation r
left join lateral (
    select x.note, x.created_at, count(*) over () as cnt
    from payment_reconciliation_notes x
    where x.business_id = r.business_id and x.provider_code = r.provider_code and x.provider_ref = r.provider_ref
    order by x.created_at desc, x.id desc
    limit 1
) n on true
where r.business_id = @business_id
  and (sqlc.narg('provider_code')::text is null or r.provider_code = sqlc.narg('provider_code')::text)
  and (sqlc.narg('status')::text is null or r.status = sqlc.narg('status')::text)
  and (sqlc.narg('from_at')::timestamptz is null or r.event_at >= sqlc.narg('from_at')::timestamptz)
  and (sqlc.narg('to_at')::timestamptz is null or r.event_at < sqlc.narg('to_at')::timestamptz)
order by r.event_at desc, r.provider_ref
limit @lim offset @off;

-- name: ReconciliationSummary :many
select status, count(*)::bigint as n,
       coalesce(sum(coalesce(provider_gross, pos_amount)), 0)::bigint as amount
from payment_reconciliation
where business_id = @business_id
  and (sqlc.narg('provider_code')::text is null or provider_code = sqlc.narg('provider_code')::text)
  and (sqlc.narg('from_at')::timestamptz is null or event_at >= sqlc.narg('from_at')::timestamptz)
  and (sqlc.narg('to_at')::timestamptz is null or event_at < sqlc.narg('to_at')::timestamptz)
group by status;

-- name: SettlementByDate :many
-- Expected (POS) against received (provider) per settlement date. Only transactions with a settlement line.
select provider_code, settlement_date::date as settlement_date, count(*)::bigint as tx_count,
       coalesce(sum(provider_gross), 0)::bigint as gross,
       coalesce(sum(provider_fee), 0)::bigint as fee,
       coalesce(sum(provider_net), 0)::bigint as net,
       coalesce(sum(pos_amount), 0)::bigint as pos_amount,
       (count(*) filter (where status = 'matched'))::bigint as matched,
       (count(*) filter (where status = 'amount_mismatch'))::bigint as amount_mismatch,
       (count(*) filter (where status = 'missing_in_pos'))::bigint as missing_in_pos
from payment_reconciliation
where business_id = @business_id and settlement_date is not null
  and (sqlc.narg('provider_code')::text is null or provider_code = sqlc.narg('provider_code')::text)
  and (sqlc.narg('from_date')::date is null or settlement_date >= sqlc.narg('from_date')::date)
  and (sqlc.narg('to_date')::date is null or settlement_date <= sqlc.narg('to_date')::date)
group by provider_code, settlement_date
order by settlement_date desc, provider_code;

-- name: SettlementOpen :many
-- Money the POS captured that no settlement line shows: not yet covered (unsettled) or covered but absent.
select provider_code, status, count(*)::bigint as n, coalesce(sum(pos_amount), 0)::bigint as amount
from payment_reconciliation
where business_id = @business_id and status in ('unsettled', 'missing_in_provider')
  and (sqlc.narg('provider_code')::text is null or provider_code = sqlc.narg('provider_code')::text)
group by provider_code, status
order by provider_code, status;

-- name: GetBusinessTimezone :one
select timezone from businesses where id = @business_id;
