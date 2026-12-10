-- 0057: account contact change, advanced receipt options, customer address (PAR-19). Expand only.
-- Not mirrored in docs/architecture/schema.sql, like 0003 onward.
--
-- 1. otp_challenges.purpose gains 'change_contact': the code a signed-in person types to prove the new
--    phone or email before it replaces the old one. The pending value is the challenge's own `contact`.
-- 2. Advanced receipt options (business_settings), all off or empty by default so a receipt does not change
--    until the owner opens the "Lanjutan" panel: total quantity, hide the tax percent, customer address,
--    signature box for kasbon, the customer's points, the day's sequence number, and a display prefix.
--    The prefix only changes how the number is shown (print and digital receipt); orders.number is never
--    rewritten, so numbers stay unique and the sale itself is untouched.
-- 3. customers.address, optional free text printed under the customer name when the owner asks for it.

alter table otp_challenges drop constraint if exists otp_challenges_purpose_check;
alter table otp_challenges add constraint otp_challenges_purpose_check
    check (purpose in ('verify_contact', 'reset_password', 'change_contact'));

alter table business_settings
    add column if not exists receipt_show_total_qty        boolean not null default false,
    add column if not exists receipt_hide_tax_percent      boolean not null default false,
    add column if not exists receipt_show_customer_address boolean not null default false,
    add column if not exists receipt_show_debt_signature   boolean not null default false,
    add column if not exists receipt_show_points           boolean not null default false,
    add column if not exists receipt_show_sequence         boolean not null default false,
    add column if not exists receipt_number_prefix         text not null default ''
        check (receipt_number_prefix ~ '^[A-Za-z0-9-]{0,10}$');

alter table customers add column if not exists address text check (address is null or char_length(address) <= 300);
