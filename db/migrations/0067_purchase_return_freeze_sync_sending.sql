-- 0067: (1) a purchase return is frozen once sent; (2) accounting sync pushes get a "sending" status and retry
-- scheduling. Expand only. Specs: docs/specs/modules/inventory-purchasing.md (Retur), finance-accounting.md.

-- 1. Once a return to a supplier is sent (the goods left, stock went down, the credit note was written) nothing about
--    it changes: not the header (supplier, outlet, total, note, number), not the lines, and it never goes back to
--    draft. Only updated_at may move. A cancelled return is frozen the same way. Lines can be added, replaced or
--    deleted only while the parent is a draft. Errcode P0001 (plain raise exception), like the other guards.
create function purchase_returns_guard() returns trigger
    language plpgsql
    as $$
declare
    parent_status text;
begin
    if tg_table_name = 'purchase_returns' then
        if old.status in ('sent', 'cancelled') then
            if new.id is distinct from old.id or new.business_id is distinct from old.business_id
                or new.number is distinct from old.number or new.supplier_id is distinct from old.supplier_id
                or new.outlet_id is distinct from old.outlet_id or new.status is distinct from old.status
                or new.settlement is distinct from old.settlement or new.note is distinct from old.note
                or new.total is distinct from old.total or new.created_by is distinct from old.created_by
                or new.created_at is distinct from old.created_at or new.sent_at is distinct from old.sent_at
                or new.cancelled_at is distinct from old.cancelled_at then
                raise exception 'purchase_returns: retur yang sudah dikirim atau dibatalkan tidak bisa diubah';
            end if;
        end if;
        return new;
    end if;
    -- purchase_return_lines
    select status into parent_status from purchase_returns
        where business_id = coalesce(new.business_id, old.business_id) and id = coalesce(new.return_id, old.return_id);
    if parent_status is not null and parent_status <> 'draft' then
        raise exception 'purchase_return_lines: baris retur yang sudah dikirim atau dibatalkan tidak bisa diubah';
    end if;
    return coalesce(new, old);
end
$$;
create trigger purchase_returns_guard before update on purchase_returns
    for each row execute function purchase_returns_guard();
create trigger purchase_return_lines_guard before insert or update or delete on purchase_return_lines
    for each row execute function purchase_returns_guard();

-- 2. Sync pushes: pending -> sending (claimed, the provider is being called) -> sent | pending (retry scheduled at
--    next_attempt_at, with backoff) | failed (attempts used up, or a problem a retry cannot fix such as an unmapped
--    account; shown in admin with a manual retry). sending_at lets a crashed pass be recovered after a timeout.
alter table accounting_sync_pushes drop constraint if exists accounting_sync_pushes_status_check;
alter table accounting_sync_pushes add constraint accounting_sync_pushes_status_check
    check (status in ('pending', 'sending', 'sent', 'failed')) not valid;
alter table accounting_sync_pushes validate constraint accounting_sync_pushes_status_check;
alter table accounting_sync_pushes add column sending_at timestamptz;
alter table accounting_sync_pushes add column next_attempt_at timestamptz;
