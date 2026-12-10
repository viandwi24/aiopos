-- What a device is told about its business and outlet (entity "settings"). Called inside the
-- read transaction of the device's business. cash_variance_note_threshold stays on the server:
-- the blind close is judged there.

-- name: GetDeviceSettings :one
select b.name as business_name, b.timezone, b.currency,
       s.tax_rate_bp, s.tax_name, s.extra_taxes, s.fees, s.tax_inclusive, s.tax_includes_service, s.service_charge_bp, s.service_order_types,
       s.rounding_mode, s.rounding_unit, s.order_types_enabled, s.require_shift, s.blind_close, s.auto_lock_minutes,
       s.preset, s.logo_file_id, s.receipt_show_logo, s.receipt_show_address, s.receipt_show_cashier, s.receipt_show_qr, s.receipt_footer, s.receipt_auto_print,
       s.receipt_show_total_qty, s.receipt_hide_tax_percent, s.receipt_show_customer_address, s.receipt_show_debt_signature, s.receipt_show_points, s.receipt_show_sequence, s.receipt_number_prefix,
       o.name as outlet_name, o.code as outlet_code, o.address as outlet_address, o.phone as outlet_phone
from business_settings s
join businesses b on b.id = s.business_id
join outlets o on o.business_id = s.business_id and o.id = @outlet_id
where s.business_id = @business_id;

-- name: BusinessTimezone :one
-- The time zone of the business of the transaction, for modules that report per local day.
select timezone from businesses where id = @business_id;

-- name: GetBusinessSettings :one
-- The whole settings row for the admin (the device gets GetDeviceSettings, without server-side fields).
select tax_rate_bp, tax_name, extra_taxes, fees, tax_inclusive, tax_includes_service, service_charge_bp, service_order_types,
       rounding_mode, rounding_unit, order_types_enabled, require_shift, blind_close,
       cash_variance_note_threshold, auto_lock_minutes,
       receipt_show_logo, receipt_show_address, receipt_show_cashier, receipt_show_qr,
       receipt_footer, receipt_auto_print, preset, logo_file_id,
       receipt_show_total_qty, receipt_hide_tax_percent, receipt_show_customer_address, receipt_show_debt_signature, receipt_show_points, receipt_show_sequence, receipt_number_prefix
from business_settings
where business_id = @business_id;

-- name: GetBusinessSettingsForUpdate :one
-- The same row, locked: an admin change reads, applies the patch and writes in one transaction.
select tax_rate_bp, tax_name, extra_taxes, fees, tax_inclusive, tax_includes_service, service_charge_bp, service_order_types,
       rounding_mode, rounding_unit, order_types_enabled, require_shift, blind_close,
       cash_variance_note_threshold, auto_lock_minutes,
       receipt_show_logo, receipt_show_address, receipt_show_cashier, receipt_show_qr,
       receipt_footer, receipt_auto_print, preset, logo_file_id,
       receipt_show_total_qty, receipt_hide_tax_percent, receipt_show_customer_address, receipt_show_debt_signature, receipt_show_points, receipt_show_sequence, receipt_number_prefix
from business_settings
where business_id = @business_id
for update;

-- name: UpdateBusinessSettings :exec
-- Whoever runs this must also write change_log (RecordSettingsChange) in the same transaction.
update business_settings set
    tax_rate_bp = @tax_rate_bp, tax_name = @tax_name, extra_taxes = @extra_taxes, fees = @fees, tax_inclusive = @tax_inclusive, tax_includes_service = @tax_includes_service,
    service_charge_bp = @service_charge_bp, service_order_types = @service_order_types,
    rounding_mode = @rounding_mode, rounding_unit = @rounding_unit, order_types_enabled = @order_types_enabled,
    require_shift = @require_shift, blind_close = @blind_close,
    cash_variance_note_threshold = @cash_variance_note_threshold, auto_lock_minutes = @auto_lock_minutes,
    receipt_show_logo = @receipt_show_logo, receipt_show_address = @receipt_show_address,
    receipt_show_cashier = @receipt_show_cashier, receipt_show_qr = @receipt_show_qr,
    receipt_footer = @receipt_footer, receipt_auto_print = @receipt_auto_print,
    receipt_show_total_qty = @receipt_show_total_qty, receipt_hide_tax_percent = @receipt_hide_tax_percent,
    receipt_show_customer_address = @receipt_show_customer_address, receipt_show_debt_signature = @receipt_show_debt_signature,
    receipt_show_points = @receipt_show_points, receipt_show_sequence = @receipt_show_sequence,
    receipt_number_prefix = @receipt_number_prefix,
    updated_at = now()
where business_id = @business_id;
