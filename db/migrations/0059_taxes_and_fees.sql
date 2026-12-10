-- 0059 (PAR-16): several named taxes and extra named fees. Expand only. Spec: docs/specs/sales.md (CORE-13,
-- "Pajak ganda dan biaya tambahan"), docs/architecture/data-model.md section 4. Not mirrored in
-- docs/architecture/schema.sql.
--
-- 1. business_settings: the tax of tax_rate_bp stays THE default tax and gets a name (tax_name, "Pajak"); extra_taxes
--    holds further named taxes [{id, name, rate_bp, compound}]; fees holds the extra fees
--    [{id, name, kind, value, taxable, order_types}]. Both lists are empty, so a business that sets nothing is
--    computed exactly as before (one tax, one service charge). No rate is ever filled in by us (rule 8): the owner
--    enters every number. The lists live in the settings row (a handful of entries, changed together with the rest
--    of the settings, in the same audit and change feed) instead of tables of their own.
-- 2. orders: fee_total (the sum of the extra fees; zero for every order before this migration) and charges, the
--    amount of every tax and fee as computed: {"taxes": [{name, rate_bp, compound, amount}],
--    "fees": [{name, kind, value, taxable, amount}]}. '{}' for an order with one tax and no fee. The rates the order
--    was priced with are copied into orders.ext (taxes, fees) like service_order_types (CORE-13 rule 6).
-- 3. refunds: fee_total and charges ({"taxes": [{amount}], "fees": [{amount}]}), what each refund gave back per tax and
--    per fee, so reports and later refunds are exact. Refunds stay append-only (0001 triggers).

alter table business_settings
    add column tax_name text not null default 'Pajak' check (char_length(tax_name) between 1 and 40),
    add column extra_taxes jsonb not null default '[]' check (jsonb_typeof(extra_taxes) = 'array'),
    add column fees jsonb not null default '[]' check (jsonb_typeof(fees) = 'array');

alter table orders
    add column fee_total bigint not null default 0 check (fee_total >= 0),
    add column charges jsonb not null default '{}' check (jsonb_typeof(charges) = 'object');

alter table refunds
    add column fee_total bigint not null default 0 check (fee_total >= 0),
    add column charges jsonb not null default '{}' check (jsonb_typeof(charges) = 'object');

-- 4. fnb_qr_orders.pay_pricing (PAR-16, repairs PAR-11): the pricing block (tax, service, fees, rounding) the pay-now total
--    was quoted with. The till prices the bill it makes from this copy, not from the settings of the moment, so a settings
--    change between the guest's payment and the till's bill can no longer leave the bill over or short of the paid amount.
--    Null for a request paid at the till and for pay-now requests made before this migration (the till then uses its settings).
alter table fnb_qr_orders add column pay_pricing jsonb check (pay_pricing is null or jsonb_typeof(pay_pricing) = 'object');
