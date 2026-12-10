-- Digital receipt links (CORE-22, db/migrations/0022_receipt_links.sql).

-- name: FindLink :one
-- Runs in tenant.LookupTx with ReceiptTokenHash: the lookup policy shows this one row, or nothing.
select business_id, order_id from receipt_links where token_hash = @token_hash;

-- name: InsertLink :execrows
-- A resent link is not an error: the same token for the same order is already there.
insert into receipt_links (business_id, token_hash, order_id, device_id, created_by, created_at)
values (@business_id, @token_hash, @order_id, @device_id, @created_by, @created_at)
on conflict do nothing;

-- name: LinkOrderOf :one
-- The order a stored token belongs to, to tell a resend from a token reused for another order.
select order_id from receipt_links where business_id = @business_id and token_hash = @token_hash;

-- name: OrderForLink :one
select outlet_id, status from orders where business_id = @business_id and id = @id;

-- name: ReceiptHeader :one
-- Everything the public page shows above the lines. Customer fields are never read here.
select b.name as business_name, b.timezone,
       o.name as outlet_name, o.address as outlet_address,
       r.number, r.status, r.created_at, r.closed_at,
       r.subtotal, r.discount_total, r.service_charge_total, r.tax_total, r.rounding, r.total, r.refunded_total, r.charges,
       coalesce(m.display_name, '')::text as cashier_name,
       r.tax_rate_bp,
       s.receipt_show_logo, s.receipt_show_address, s.receipt_show_cashier, s.receipt_footer, s.logo_file_id,
       s.receipt_show_total_qty, s.receipt_hide_tax_percent, s.receipt_show_sequence, s.receipt_number_prefix
from orders r
join businesses b on b.id = r.business_id
join outlets o on o.business_id = r.business_id and o.id = r.outlet_id
join business_settings s on s.business_id = r.business_id
left join memberships m on m.business_id = r.business_id and m.id = coalesce(r.closed_by, r.created_by)
where r.business_id = @business_id and r.id = @order_id;

-- name: ReceiptLines :many
select id, product_name, variant_name, qty::text as qty, unit_price, modifiers_total, gross, modifiers
from order_lines
where business_id = @business_id and order_id = @order_id and status = 'active'
order by created_at, id;

-- name: ReceiptPayments :many
select coalesce(pm.name, p.method_code)::text as method_name, p.amount, coalesce(p.change_due, 0)::bigint as change_due
from payments p
left join payment_methods pm on pm.business_id = p.business_id and pm.code = p.method_code
where p.business_id = @business_id and p.order_id = @order_id and p.status = 'captured'
order by p.created_at, p.id;

-- name: IsMember :one
-- The actor of receipt.link must be a member of the device's business (core/sync/api Handler).
select exists (select 1 from memberships where business_id = @business_id and id = @id);

-- Receipt reviews (PAR-10, db/migrations/0050_receipt_reviews.sql).

-- name: ReviewTarget :one
-- What the public review needs to know about the order behind a token: is it paid, when, and is the feature on.
select o.status, o.closed_at, s.receipt_reviews_enabled
from orders o
join business_settings s on s.business_id = o.business_id
where o.business_id = @business_id and o.id = @order_id;

-- name: ReviewExists :one
select exists (select 1 from receipt_reviews where business_id = @business_id and order_id = @order_id);

-- name: InsertReview :execrows
-- One review per order: a second one inserts nothing.
insert into receipt_reviews (id, business_id, order_id, rating, comment, nickname, created_at)
values (@id, @business_id, @order_id, @rating, @comment, @nickname, @created_at)
on conflict (business_id, order_id) do nothing;

-- name: ReviewSummary :one
-- Visible reviews only. average is rounded to two decimals; recent counts the last seven days.
select count(*)::bigint as total,
       coalesce(round(avg(rating)::numeric, 2), 0)::float8 as average,
       count(*) filter (where rating = 1)::bigint as r1,
       count(*) filter (where rating = 2)::bigint as r2,
       count(*) filter (where rating = 3)::bigint as r3,
       count(*) filter (where rating = 4)::bigint as r4,
       count(*) filter (where rating = 5)::bigint as r5,
       count(*) filter (where created_at >= @since)::bigint as recent
from receipt_reviews
where business_id = @business_id and hidden_at is null;

-- name: ListReviews :many
-- Newest first. rating 0 = every star; include_hidden shows the hidden ones too (marked by hidden_at).
select r.id, r.order_id, o.number as order_number, r.rating, r.comment, r.nickname, r.created_at, r.hidden_at, r.hidden_reason
from receipt_reviews r
join orders o on o.business_id = r.business_id and o.id = r.order_id
where r.business_id = @business_id
  and (@rating::int = 0 or r.rating = @rating::int)
  and (@include_hidden::boolean or r.hidden_at is null)
order by r.created_at desc, r.id desc
limit @max_rows offset @skip_rows;

-- name: CountReviews :one
select count(*)::bigint from receipt_reviews r
where r.business_id = @business_id
  and (@rating::int = 0 or r.rating = @rating::int)
  and (@include_hidden::boolean or r.hidden_at is null);

-- name: HideReview :one
-- Only a visible review is hidden; sets nothing and returns no row otherwise.
update receipt_reviews set hidden_at = @hidden_at, hidden_reason = @hidden_reason, hidden_by = @hidden_by
where business_id = @business_id and id = @id and hidden_at is null
returning id, order_id;

-- name: ReviewHidden :one
-- Tells "no such review" (no row) from "already hidden" after HideReview returned nothing.
select (hidden_at is not null)::boolean as hidden from receipt_reviews where business_id = @business_id and id = @id;

-- name: ReviewsEnabled :one
select receipt_reviews_enabled from business_settings where business_id = @business_id;

-- name: SetReviewsEnabled :execrows
update business_settings set receipt_reviews_enabled = @enabled where business_id = @business_id;

-- name: InsertAuditLog :exec
insert into audit_log (business_id, actor_membership_id, actor_user_id, action, target_type, target_id, data)
values (@business_id, @actor_membership_id, @actor_user_id, @action, @target_type, @target_id, @data);
