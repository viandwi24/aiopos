-- change_log: make commit order equal seq order within a business.
--
-- seq is a bigserial, handed out at insert time, not at commit time. Two transactions of the same
-- business can therefore commit in the opposite order of their seq. A device that pulls between
-- the two commits gets the higher seq, moves its cursor past the lower one, and never receives
-- that change (seq > cursor does not return it later).
--
-- Fix: a BEFORE INSERT trigger takes a transaction-level advisory lock per business and only then
-- draws seq from the sequence. The lock is held until commit, so writers of one business are
-- serialized from their first change_log insert to their commit, and the seq they draw is
-- ascending in commit order. Pull and Bootstrap need no change.
--
-- Costs and effects, on purpose:
--   - Another business is never blocked (the lock key is the business).
--   - Gaps in seq stay possible (the column default draws a value first, the trigger replaces it;
--     rollbacks burn values). Cursors only compare, so gaps are harmless.
--   - A transaction that writes change_log early and then works for long holds the lock for that
--     long. Handlers should write change_log late in the transaction.
--   - Two transactions that take this lock and other row locks in opposite orders can deadlock;
--     Postgres aborts one and the sync layer answers it as retry.
create function change_log_assign_seq() returns trigger
language plpgsql as $$
begin
    perform pg_advisory_xact_lock(hashtextextended(new.business_id::text, 0));
    new.seq := nextval(pg_get_serial_sequence('change_log', 'seq'));
    return new;
end
$$;

create trigger change_log_assign_seq
    before insert on change_log
    for each row execute function change_log_assign_seq();
