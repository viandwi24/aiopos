-- Shift per drawer from a device (CORE-25, shift.open). Design: docs/specs/cash.md.
-- Not mirrored in docs/architecture/schema.sql (which stays equal to 0001 + 0002), like 0003 to 0007.

-- A shift the device opened offline while the server already had another open shift on the same
-- drawer is kept, not dropped, and marked 'conflict'. The partial unique index
-- shifts_one_open_per_drawer only covers 'open', so the rule "one open shift per drawer" still holds
-- in the database; an admin looks at the conflict (review_code) and its sales stay linked to it.
alter table shifts drop constraint shifts_status_check;
alter table shifts add constraint shifts_status_check check (status in ('open', 'closed', 'conflict'));
alter table shifts drop constraint shifts_check;
alter table shifts add constraint shifts_open_or_closed check (
    (status in ('open', 'conflict') and closed_at is null)
    or (status = 'closed' and closed_at is not null and counted_cash is not null));

-- Why a shift needs a look (shift_conflict). Null for a normal one.
alter table shifts add column review_code text;
