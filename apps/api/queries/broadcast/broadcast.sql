-- Module crm.broadcast (MOD-10). Every query runs inside a tenant transaction (row level security decides the
-- business; business_id is still passed so keys stay tight).

-- name: GetSettings :one
select consent_wording, footer, updated_at from broadcast_settings where business_id = @business_id;

-- name: UpsertSettings :one
insert into broadcast_settings (business_id, consent_wording, footer, updated_at)
values (@business_id, @consent_wording, @footer, now())
on conflict (business_id) do update set consent_wording = excluded.consent_wording, footer = excluded.footer, updated_at = now()
returning consent_wording, footer, updated_at;

-- name: BusinessName :one
select name from businesses where id = @business_id;

-- name: CustomerForConsent :one
select name, phone, (archived_at is not null)::boolean as archived from customers where business_id = @business_id and id = @id;

-- name: GetConsent :one
select status, source, consented_at, opted_out_at, wording_snapshot, phone_digits, updated_at
from broadcast_consents where business_id = @business_id and customer_id = @customer_id;

-- name: UpsertConsent :exec
insert into broadcast_consents (business_id, customer_id, status, source, consented_at, opted_out_at, wording_snapshot, phone_digits, recorded_by, updated_at)
values (@business_id, @customer_id, @status, @source, @consented_at, @opted_out_at, @wording_snapshot, sqlc.narg(phone_digits)::text, @recorded_by, now())
on conflict (business_id, customer_id) do update set
    status = excluded.status, source = excluded.source,
    consented_at = coalesce(excluded.consented_at, broadcast_consents.consented_at),
    opted_out_at = coalesce(excluded.opted_out_at, broadcast_consents.opted_out_at),
    wording_snapshot = case when excluded.status = 'opted_in' then excluded.wording_snapshot else broadcast_consents.wording_snapshot end,
    phone_digits = case when excluded.status = 'opted_in' then excluded.phone_digits else broadcast_consents.phone_digits end,
    recorded_by = excluded.recorded_by, updated_at = now();

-- name: InsertConsentEvent :exec
insert into broadcast_consent_events (id, business_id, customer_id, kind, source, wording_snapshot, recorded_by)
values (@id, @business_id, @customer_id, @kind, @source, @wording_snapshot, @recorded_by);

-- name: ListConsentEvents :many
select kind, source, created_at from broadcast_consent_events
where business_id = @business_id and customer_id = @customer_id
order by created_at desc, id desc limit @max_rows;

-- name: ConsentSummary :one
select (count(*) filter (where k.status = 'opted_in' and c.archived_at is null and k.phone_digits = broadcast_wa_phone(c.phone)))::bigint as opted_in,
       (count(*) filter (where k.status = 'opted_out'))::bigint as opted_out
from broadcast_consents k
join customers c on c.business_id = k.business_id and c.id = k.customer_id
where k.business_id = @business_id;

-- name: CustomersWithPhone :one
select count(*)::bigint from customers
where business_id = @business_id and archived_at is null and broadcast_wa_phone(phone) is not null;

-- A customer's pending recipients stop at once when they opt out (spec: "Berhenti berlaku seketika").
-- name: SkipPendingForCustomer :execrows
update broadcast_recipients set status = 'skipped', skip_reason = 'opted_out', updated_at = now()
where business_id = @business_id and customer_id = @customer_id and status = 'pending';

-- Segment. The day filters arrive as cutoffs (now minus N days) with a flag each; min_spend 0 means "not set". Eligible = matches the filters AND opted in. last_visit and spend count paid orders only
-- (refunds taken off the spend). The phone rule is the wa.me one of docs/specs/receipts.md: digits only,
-- 0... or 8... becomes 62..., 9 to 15 digits.
-- name: SegmentCounts :one
select (count(*) filter (where k.status = 'opted_in' and k.phone_digits = broadcast_wa_phone(c.phone)))::bigint as eligible, count(*)::bigint as matching
    from customers c
    left join broadcast_consents k on k.business_id = c.business_id and k.customer_id = c.id
    left join lateral (
        select max(o.closed_at) as last_visit, coalesce(sum(o.total - o.refunded_total), 0)::bigint as spend
        from orders o
        where o.business_id = c.business_id and o.customer_id = c.id and o.status in ('paid', 'partially_refunded', 'refunded')
    ) s on true
    where c.business_id = @business_id and c.archived_at is null
      and broadcast_wa_phone(c.phone) is not null
      and (not @filter_visited::boolean or (s.last_visit is not null and s.last_visit >= @visited_since::timestamptz))
      and (not @filter_not_visited::boolean or s.last_visit is null or s.last_visit < @not_visited_since::timestamptz)
      and (s.spend >= @min_spend::bigint)
      and (@has_kasbon::boolean is not true or exists (select 1 from receivables r where r.business_id = c.business_id and r.customer_id = c.id and r.status = 'open'));

-- name: SegmentMembers :many
select c.id
    from customers c
    left join broadcast_consents k on k.business_id = c.business_id and k.customer_id = c.id
    left join lateral (
        select max(o.closed_at) as last_visit, coalesce(sum(o.total - o.refunded_total), 0)::bigint as spend
        from orders o
        where o.business_id = c.business_id and o.customer_id = c.id and o.status in ('paid', 'partially_refunded', 'refunded')
    ) s on true
    where c.business_id = @business_id and c.archived_at is null
      and broadcast_wa_phone(c.phone) is not null
      and (not @filter_visited::boolean or (s.last_visit is not null and s.last_visit >= @visited_since::timestamptz))
      and (not @filter_not_visited::boolean or s.last_visit is null or s.last_visit < @not_visited_since::timestamptz)
      and (s.spend >= @min_spend::bigint)
      and (@has_kasbon::boolean is not true or exists (select 1 from receivables r where r.business_id = c.business_id and r.customer_id = c.id and r.status = 'open'))
      and k.status = 'opted_in' and k.phone_digits = broadcast_wa_phone(c.phone)
order by c.created_at, c.id
limit @max_rows;

-- name: InsertCampaign :exec
insert into broadcast_campaigns (id, business_id, name, body, segment, mode, scheduled_at, created_by)
values (@id, @business_id, @name, @body, @segment, @mode, @scheduled_at, @created_by);

-- name: GetCampaign :one
select id, name, body, segment, mode, status, scheduled_at, started_at, finished_at, created_at
from broadcast_campaigns where business_id = @business_id and id = @id;

-- name: LockCampaign :one
select id, name, body, segment, mode, status, scheduled_at, started_at, finished_at, created_at
from broadcast_campaigns where business_id = @business_id and id = @id for update;

-- name: ListCampaigns :many
select c.id, c.name, c.mode, c.status, c.scheduled_at, c.started_at, c.finished_at, c.created_at,
       count(r.id)::bigint as total,
       (count(r.id) filter (where r.status = 'sent'))::bigint as sent,
       (count(r.id) filter (where r.status = 'delivered'))::bigint as delivered,
       (count(r.id) filter (where r.status = 'read'))::bigint as read_count,
       (count(r.id) filter (where r.status = 'failed'))::bigint as failed,
       (count(r.id) filter (where r.status = 'skipped'))::bigint as skipped,
       (count(r.id) filter (where r.status = 'pending'))::bigint as pending
from broadcast_campaigns c
left join broadcast_recipients r on r.business_id = c.business_id and r.campaign_id = c.id
where c.business_id = @business_id
group by c.id
order by c.created_at desc, c.id desc
limit @max_rows;

-- name: CampaignStats :one
select count(*)::bigint as total,
       (count(*) filter (where status = 'sent'))::bigint as sent,
       (count(*) filter (where status = 'delivered'))::bigint as delivered,
       (count(*) filter (where status = 'read'))::bigint as read_count,
       (count(*) filter (where status = 'failed'))::bigint as failed,
       (count(*) filter (where status = 'skipped'))::bigint as skipped,
       (count(*) filter (where status = 'pending'))::bigint as pending
from broadcast_recipients where business_id = @business_id and campaign_id = @campaign_id;

-- name: SetCampaignStatus :exec
update broadcast_campaigns set status = @status,
    started_at = case when @status = 'sending' then coalesce(started_at, @at) else started_at end,
    finished_at = case when @status in ('done', 'cancelled') then @at else finished_at end,
    scheduled_at = coalesce(sqlc.narg(scheduled_at)::timestamptz, scheduled_at),
    updated_at = now()
where business_id = @business_id and id = @id;

-- Campaigns a worker pass may work on: scheduled and due, or already sending (mock mode only; manual
-- campaigns are driven by the owner).
-- name: DueCampaigns :many
select id from broadcast_campaigns
where business_id = @business_id and mode = 'mock'
  and ((status = 'scheduled' and scheduled_at <= @now::timestamptz) or status = 'sending')
order by created_at, id limit 20;

-- Pending recipients of a sending campaign whose customer can no longer be messaged (opted out, no consent for the
-- phone they have now, archived) are skipped, so they never hold a campaign open (review wave 8, M3 and m3).
-- name: SkipIneligiblePending :execrows
update broadcast_recipients r set status = 'skipped', updated_at = now(),
    skip_reason = case when k.status = 'opted_out' then 'opted_out' when c.archived_at is not null then 'archived' else 'no_consent' end
from customers c
left join broadcast_consents k on k.business_id = c.business_id and k.customer_id = c.id
where r.business_id = @business_id and r.status = 'pending'
  and c.business_id = r.business_id and c.id = r.customer_id
  and exists (select 1 from broadcast_campaigns bc where bc.business_id = r.business_id and bc.id = r.campaign_id and bc.status = 'sending')
  and (c.archived_at is not null or k.status is distinct from 'opted_in' or k.phone_digits is distinct from broadcast_wa_phone(c.phone));

-- A sending campaign with nothing left pending is done.
-- name: FinishDoneCampaigns :execrows
update broadcast_campaigns c set status = 'done', finished_at = @at, updated_at = now()
where c.business_id = @business_id and c.status = 'sending'
  and not exists (select 1 from broadcast_recipients r where r.business_id = c.business_id and r.campaign_id = c.id and r.status = 'pending');

-- name: InsertRecipient :execrows
insert into broadcast_recipients (id, business_id, campaign_id, customer_id)
values (@id, @business_id, @campaign_id, @customer_id)
on conflict (business_id, campaign_id, customer_id) do nothing;

-- name: SkipPendingForCampaign :execrows
update broadcast_recipients set status = 'skipped', skip_reason = 'cancelled', updated_at = now()
where business_id = @business_id and campaign_id = @campaign_id and status = 'pending';

-- name: ListRecipients :many
select r.id, r.customer_id, c.name as customer_name, c.phone, r.status, r.skip_reason, r.error_code,
       r.sent_at, r.delivered_at, r.read_at, r.failed_at, r.created_at,
       (c.archived_at is null and coalesce(k.status = 'opted_in' and k.phone_digits = broadcast_wa_phone(c.phone), false))::boolean as opted_in
from broadcast_recipients r
join customers c on c.business_id = r.business_id and c.id = r.customer_id
left join broadcast_consents k on k.business_id = r.business_id and k.customer_id = r.customer_id
where r.business_id = @business_id and r.campaign_id = @campaign_id
  and (sqlc.narg(status)::text is null or r.status = sqlc.narg(status)::text)
  and (sqlc.narg(after_created)::timestamptz is null or (r.created_at, r.id) > (sqlc.narg(after_created)::timestamptz, sqlc.narg(after_id)::uuid))
order by r.created_at, r.id
limit @max_rows;

-- name: RecipientView :one
select r.id, r.customer_id, c.name as customer_name, r.status, r.skip_reason, r.error_code,
       r.sent_at, r.delivered_at, r.read_at, r.failed_at, r.created_at
from broadcast_recipients r
join customers c on c.business_id = r.business_id and c.id = r.customer_id
where r.business_id = @business_id and r.campaign_id = @campaign_id and r.id = @id;

-- One recipient with what a wa.me link needs, read at the moment the owner taps it.
-- name: RecipientForLink :one
select r.id, r.customer_id, c.name as customer_name, c.phone, r.status, r.skip_reason, r.error_code,
       r.sent_at, r.delivered_at, r.read_at, r.failed_at, r.created_at,
       (c.archived_at is null and coalesce(k.status = 'opted_in' and k.phone_digits = broadcast_wa_phone(c.phone), false))::boolean as opted_in
from broadcast_recipients r
join customers c on c.business_id = r.business_id and c.id = r.customer_id
left join broadcast_consents k on k.business_id = r.business_id and k.customer_id = r.customer_id
where r.business_id = @business_id and r.campaign_id = @campaign_id and r.id = @id;

-- name: GetRecipient :one
select r.id, r.campaign_id, r.customer_id, r.status, r.provider_ref
from broadcast_recipients r where r.business_id = @business_id and r.id = @id;

-- The message of one pending recipient needs the customer and the consent as they are now.
-- name: ClaimPending :many
select r.id, r.customer_id, c.name as customer_name, c.phone,
       (case when k.status = 'opted_in' and k.phone_digits is distinct from broadcast_wa_phone(c.phone) then 'none'
             else coalesce(k.status, 'none') end)::text as consent,
       (c.archived_at is not null)::boolean as archived
from broadcast_recipients r
join customers c on c.business_id = r.business_id and c.id = r.customer_id
left join broadcast_consents k on k.business_id = r.business_id and k.customer_id = r.customer_id
where r.business_id = @business_id and r.campaign_id = @campaign_id and r.status = 'pending'
order by r.created_at, r.id
limit @max_rows
for update of r skip locked;

-- name: MarkRecipientSent :execrows
update broadcast_recipients set status = 'sent', provider_ref = sqlc.narg(provider_ref)::text, sent_at = @at, updated_at = now()
where business_id = @business_id and id = @id and status = 'pending';

-- name: MarkRecipientFailed :execrows
update broadcast_recipients set status = 'failed', error_code = @error_code, failed_at = @at, updated_at = now()
where business_id = @business_id and id = @id and status = 'pending';

-- name: MarkRecipientSkipped :execrows
update broadcast_recipients set status = 'skipped', skip_reason = @skip_reason, updated_at = now()
where business_id = @business_id and id = @id and status = 'pending';

-- Status only moves forward: pending < sent < delivered < read; failed only from pending or sent.
-- name: AdvanceRecipient :one
update broadcast_recipients set status = @status::text,
    delivered_at = case when @status::text in ('delivered', 'read') then coalesce(delivered_at, @at::timestamptz) else delivered_at end,
    read_at = case when @status::text = 'read' then coalesce(read_at, @at::timestamptz) else read_at end,
    failed_at = case when @status::text = 'failed' then @at::timestamptz else failed_at end,
    error_code = case when @status::text = 'failed' then sqlc.narg(error_code)::text else error_code end,
    updated_at = now()
where business_id = @business_id and id = @id
  and ((@status::text = 'failed' and status in ('pending', 'sent'))
    or (@status::text = 'delivered' and status = 'sent')
    or (@status::text = 'read' and status in ('sent', 'delivered')))
returning customer_id;

-- name: InsertAuditLog :exec
insert into audit_log (business_id, actor_membership_id, actor_user_id, action, target_type, target_id, data)
values (@business_id, @actor_membership_id, @actor_user_id, @action, @target_type, @target_id, @data);
