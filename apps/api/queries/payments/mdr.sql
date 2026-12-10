-- MDR the owner types per payment method (docs/specs/payments.md "MDR"). Append-only, never prefilled.

-- name: ListMdrRates :many
select r.id, r.method_code, coalesce(m.name, r.method_code)::text as method_name, r.pct_bp, r.fixed_amount,
       r.effective_from, r.note, r.created_at
from payment_mdr_rates r
left join payment_methods m on m.business_id = r.business_id and m.code = r.method_code
where r.business_id = @business_id
order by r.method_code, r.effective_from desc, r.created_at desc, r.id desc;

-- name: GetMdrRate :one
select r.id, r.method_code, coalesce(m.name, r.method_code)::text as method_name, r.pct_bp, r.fixed_amount,
       r.effective_from, r.note, r.created_at
from payment_mdr_rates r
left join payment_methods m on m.business_id = r.business_id and m.code = r.method_code
where r.business_id = @business_id and r.id = @id;

-- name: MethodKindOf :one
select kind from payment_methods where business_id = @business_id and code = @code;

-- name: InsertMdrRate :exec
insert into payment_mdr_rates (id, business_id, method_code, pct_bp, fixed_amount, effective_from, note, created_by)
values (@id, @business_id, @method_code, @pct_bp, @fixed_amount, @effective_from, @note, @created_by);
